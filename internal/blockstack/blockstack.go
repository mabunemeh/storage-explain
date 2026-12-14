package blockstack

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/mabunemeh/storage-explain/internal/model"
)

const sectorBytes = 512

// Resolve traces the Linux block device hierarchy backing major:minor under root
// (live "/" when root == "", or an offline snapshot / host root like "/host").
func Resolve(root string, major, minor int, mountSource string) model.BlockStack {
	sysRoot := root
	if sysRoot == "" {
		sysRoot = "/"
	}

	var startDir string
	if major == 0 {
		// Virtual, network, and some multi-device filesystems (like btrfs) report major 0.
		// If mountSource looks like /dev/<name>, try resolving it in /sys/class/block or /sys/block.
		if strings.HasPrefix(mountSource, "/dev/") {
			base := path.Base(mountSource)
			if dir, ok := findNamedBlockDir(sysRoot, base); ok {
				startDir = dir
			}
		}
		if startDir == "" {
			return model.BlockStack{
				Status: model.BlockStackNotApplicable,
				Reason: "filesystem is not backed by a block device (major 0)",
			}
		}
	} else {
		candidate, err := findDevBlockDir(sysRoot, root != "", major, minor)
		if err != nil {
			return model.BlockStack{
				Status: model.BlockStackSourceError,
				Reason: fmt.Sprintf("read /sys/dev/block/%d:%d: %v", major, minor, err),
			}
		}
		startDir = candidate
	}

	type queueItem struct {
		dir      string
		hintName string
	}

	visited := make(map[string]bool)
	var devices []model.BlockDevice
	var rootDevName string

	queue := []queueItem{{dir: startDir}}
	for len(queue) > 0 {
		item := queue[0]
		queue = queue[1:]

		dev, slaveItems := inspectDeviceDir(sysRoot, item.dir, item.hintName)
		if rootDevName == "" {
			rootDevName = dev.Name
		}

		visitKey := dev.Name
		if visitKey == "" {
			visitKey = item.dir
		}
		if visited[visitKey] {
			continue
		}
		visited[visitKey] = true

		devices = append(devices, dev)
		for _, child := range slaveItems {
			if !visited[child.hintName] {
				queue = append(queue, queueItem{dir: child.dir, hintName: child.hintName})
			}
		}
	}

	return model.BlockStack{
		Status:     model.BlockStackOK,
		RootDevice: rootDevName,
		Devices:    devices,
	}
}

type childRef struct {
	dir      string
	hintName string
}

func inspectDeviceDir(sysRoot, devDir, hintName string) (model.BlockDevice, []childRef) {
	realDir := devDir
	if eval, err := filepath.EvalSymlinks(devDir); err == nil {
		realDir = eval
	}

	uevent := parseUevent(filepath.Join(realDir, "uevent"))
	name := uevent["DEVNAME"]
	if name == "" {
		if hintName != "" {
			name = hintName
		} else {
			base := filepath.Base(realDir)
			if !strings.Contains(base, ":") {
				name = base
			}
		}
	}
	// Strip any leading path component (rare in uevent DEVNAME).
	if idx := strings.LastIndexByte(name, '/'); idx >= 0 {
		name = name[idx+1:]
	}

	major, minor := parseDevNumbers(readTrimmed(filepath.Join(realDir, "dev")))
	if major == 0 && minor == 0 {
		if maj, err := strconv.Atoi(uevent["MAJOR"]); err == nil {
			major = maj
		}
		if min, err := strconv.Atoi(uevent["MINOR"]); err == nil {
			minor = min
		}
	}
	if name == "" {
		name = fmt.Sprintf("%d:%d", major, minor)
	}

	var sizeBytes *uint64
	if rawSize := readTrimmed(filepath.Join(realDir, "size")); rawSize != "" {
		if sectors, err := strconv.ParseUint(rawSize, 10, 64); err == nil {
			b := sectors * sectorBytes
			sizeBytes = &b
		}
	}

	readOnly := readTrimmed(filepath.Join(realDir, "ro")) == "1"

	var rotational *bool
	if rawRot := readTrimmed(filepath.Join(realDir, "queue", "rotational")); rawRot != "" {
		v := rawRot == "1"
		rotational = &v
	}

	scheduler := parseScheduler(readTrimmed(filepath.Join(realDir, "queue", "scheduler")))
	vendor := readTrimmed(filepath.Join(realDir, "device", "vendor"))
	modelStr := readTrimmed(filepath.Join(realDir, "device", "model"))
	serial := firstNonEmpty(
		readTrimmed(filepath.Join(realDir, "serial")),
		readTrimmed(filepath.Join(realDir, "device", "serial")),
	)

	dmInfo := readDMInfo(realDir)
	mdInfo := readMDInfo(realDir)
	var rbdInfo *model.RBDInfo
	if strings.HasPrefix(name, "rbd") {
		rbdInfo = readRBDInfo(sysRoot, name)
	}
	backingFile := readTrimmed(filepath.Join(realDir, "loop", "backing_file"))

	isPartition := fileExists(filepath.Join(realDir, "partition")) || uevent["DEVTYPE"] == "partition"
	kind := classifyDevice(name, isPartition, dmInfo, mdInfo, rbdInfo)

	// Collect lower-layer slaves.
	var slaveNames []string
	var children []childRef

	slavesDir := filepath.Join(realDir, "slaves")
	if entries, err := os.ReadDir(slavesDir); err == nil && len(entries) > 0 {
		names := make([]string, 0, len(entries))
		for _, e := range entries {
			names = append(names, e.Name())
		}
		sort.Strings(names)
		for _, sName := range names {
			slaveNames = append(slaveNames, sName)
			sPath := filepath.Join(slavesDir, sName)
			if isSysfsDeviceDir(sPath) {
				children = append(children, childRef{dir: sPath, hintName: sName})
			} else if namedDir, ok := findNamedBlockDir(sysRoot, sName); ok {
				children = append(children, childRef{dir: namedDir, hintName: sName})
			}
		}
	} else if isPartition {
		// Partitions sit beneath a parent whole-disk in sysfs (e.g. sda/sda1).
		parentDir := filepath.Dir(realDir)
		if parentDir != realDir && isSysfsDeviceDir(parentDir) {
			pUevent := parseUevent(filepath.Join(parentDir, "uevent"))
			pName := pUevent["DEVNAME"]
			if pName == "" {
				pName = filepath.Base(parentDir)
			}
			if pName != "" && pName != name {
				slaveNames = append(slaveNames, pName)
				children = append(children, childRef{dir: parentDir, hintName: pName})
			}
		} else if pName := parentDiskName(name); pName != "" && pName != name {
			if namedDir, ok := findNamedBlockDir(sysRoot, pName); ok {
				slaveNames = append(slaveNames, pName)
				children = append(children, childRef{dir: namedDir, hintName: pName})
			}
		}
	}

	dev := model.BlockDevice{
		Name:        name,
		Major:       major,
		Minor:       minor,
		Kind:        kind,
		SizeBytes:   sizeBytes,
		ReadOnly:    readOnly,
		Rotational:  rotational,
		Scheduler:   scheduler,
		Vendor:      vendor,
		Model:       modelStr,
		Serial:      serial,
		DM:          dmInfo,
		MD:          mdInfo,
		RBD:         rbdInfo,
		BackingFile: backingFile,
		Slaves:      slaveNames,
	}
	return dev, children
}

func readDMInfo(devDir string) *model.DMInfo {
	dmName := readTrimmed(filepath.Join(devDir, "dm", "name"))
	dmUUID := readTrimmed(filepath.Join(devDir, "dm", "uuid"))
	if dmName == "" && dmUUID == "" {
		return nil
	}
	info := &model.DMInfo{
		Name: dmName,
		UUID: dmUUID,
	}
	if strings.HasPrefix(dmUUID, "LVM-") {
		vg, lv := parseLVMName(dmName)
		info.VG = vg
		info.LV = lv
		if strings.HasSuffix(dmUUID, "-tpool") || strings.HasSuffix(dmName, "-tpool") || strings.HasSuffix(dmName, "_tdata") {
			info.Thin = true
		}
	}
	return info
}

func readMDInfo(devDir string) *model.MDInfo {
	level := readTrimmed(filepath.Join(devDir, "md", "level"))
	state := readTrimmed(filepath.Join(devDir, "md", "array_state"))
	if level == "" && state == "" {
		return nil
	}
	info := &model.MDInfo{
		Level:      level,
		SyncAction: readTrimmed(filepath.Join(devDir, "md", "sync_action")),
		ArrayState: state,
	}
	if raw := readTrimmed(filepath.Join(devDir, "md", "raid_disks")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil {
			info.RaidDisks = &n
		}
	}
	if raw := readTrimmed(filepath.Join(devDir, "md", "degraded")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil {
			info.Degraded = &n
		}
	}
	return info
}

func readRBDInfo(sysRoot, devName string) *model.RBDInfo {
	id := strings.TrimPrefix(devName, "rbd")
	if idx := strings.IndexByte(id, 'p'); idx >= 0 {
		id = id[:idx]
	}
	if id == "" {
		return nil
	}
	rbdDir := filepath.Join(sysRoot, "sys", "bus", "rbd", "devices", id)
	pool := readTrimmed(filepath.Join(rbdDir, "pool"))
	image := readTrimmed(filepath.Join(rbdDir, "name"))
	fsid := readTrimmed(filepath.Join(rbdDir, "cluster_fsid"))
	if pool == "" && image == "" && fsid == "" {
		return nil
	}
	return &model.RBDInfo{
		Pool:        pool,
		Image:       image,
		ClusterFSID: fsid,
	}
}

func classifyDevice(name string, isPartition bool, dm *model.DMInfo, md *model.MDInfo, rbd *model.RBDInfo) string {
	if dm != nil {
		switch {
		case strings.HasPrefix(dm.UUID, "LVM-"):
			return "lvm"
		case strings.HasPrefix(dm.UUID, "CRYPT-"):
			return "luks"
		case strings.HasPrefix(dm.UUID, "mpath-"):
			return "multipath"
		default:
			return "dm"
		}
	}
	if md != nil || (strings.HasPrefix(name, "md") && !isPartition) {
		return "mdraid"
	}
	if isPartition {
		return "partition"
	}
	if rbd != nil || strings.HasPrefix(name, "rbd") {
		return "rbd"
	}
	if strings.HasPrefix(name, "nvme") {
		return "nvme"
	}
	if strings.HasPrefix(name, "vd") {
		return "virtio"
	}
	if strings.HasPrefix(name, "loop") {
		return "loop"
	}
	return "disk"
}

// parseLVMName splits a Device Mapper LVM name (e.g. "vg--data-pg--vol")
// into volume group ("vg-data") and logical volume ("pg-vol").
func parseLVMName(dmName string) (vg, lv string) {
	// Walk looking for a single '-' that is not part of '--'.
	for i := 0; i < len(dmName); i++ {
		if dmName[i] == '-' {
			if i+1 < len(dmName) && dmName[i+1] == '-' {
				i++ // skip escaped literal hyphen
				continue
			}
			vg = strings.ReplaceAll(dmName[:i], "--", "-")
			lv = strings.ReplaceAll(dmName[i+1:], "--", "-")
			return vg, lv
		}
	}
	return "", ""
}

// parentDiskName infers the whole-disk name for a Linux partition name
// (e.g., sda1 -> sda, vdb2 -> vdb, nvme0n1p2 -> nvme0n1, rbd0p1 -> rbd0).
func parentDiskName(partName string) string {
	if partName == "" {
		return ""
	}
	// Trim trailing digits.
	i := len(partName)
	for i > 0 && partName[i-1] >= '0' && partName[i-1] <= '9' {
		i--
	}
	if i == len(partName) || i == 0 {
		return ""
	}
	prefix := partName[:i]
	// Devices whose names end with a digit insert 'p' before the partition number.
	if strings.HasSuffix(prefix, "p") && len(prefix) >= 2 {
		prev := prefix[len(prefix)-2]
		if prev >= '0' && prev <= '9' {
			return prefix[:len(prefix)-1]
		}
	}
	return prefix
}

func findDevBlockDir(sysRoot string, allowPortable bool, major, minor int) (string, error) {
	primary := filepath.Join(sysRoot, "sys", "dev", "block", fmt.Sprintf("%d:%d", major, minor))
	info, err := os.Stat(primary)
	if err == nil {
		if !info.IsDir() {
			return "", fmt.Errorf("%s is not a directory", primary)
		}
		return primary, nil
	}
	if allowPortable {
		// Allow underscore-delimited dev directories (e.g. 253_16) in git-tracked
		// offline fixtures so repositories remain portable across filesystems
		// that disallow colons in filenames.
		alt := filepath.Join(sysRoot, "sys", "dev", "block", fmt.Sprintf("%d_%d", major, minor))
		if altInfo, altErr := os.Stat(alt); altErr == nil && altInfo.IsDir() {
			return alt, nil
		}
	}
	return "", err
}

func findNamedBlockDir(sysRoot, name string) (string, bool) {
	candidates := []string{
		filepath.Join(sysRoot, "sys", "class", "block", name),
		filepath.Join(sysRoot, "sys", "block", name),
	}
	for _, c := range candidates {
		if isSysfsDeviceDir(c) {
			return c, true
		}
	}
	return "", false
}

func isSysfsDeviceDir(dir string) bool {
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		return false
	}
	return fileExists(filepath.Join(dir, "dev")) ||
		fileExists(filepath.Join(dir, "uevent")) ||
		fileExists(filepath.Join(dir, "size"))
}

func parseUevent(p string) map[string]string {
	out := make(map[string]string)
	data, err := os.ReadFile(p)
	if err != nil {
		return out
	}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if k, v, ok := strings.Cut(line, "="); ok {
			out[k] = v
		}
	}
	return out
}

func parseDevNumbers(raw string) (int, int) {
	majStr, minStr, ok := strings.Cut(raw, ":")
	if !ok {
		return 0, 0
	}
	maj, err1 := strconv.Atoi(majStr)
	min, err2 := strconv.Atoi(minStr)
	if err1 != nil || err2 != nil {
		return 0, 0
	}
	return maj, min
}

func parseScheduler(raw string) string {
	if raw == "" {
		return ""
	}
	for _, tok := range strings.Fields(raw) {
		if strings.HasPrefix(tok, "[") && strings.HasSuffix(tok, "]") && len(tok) > 2 {
			return tok[1 : len(tok)-1]
		}
	}
	return raw
}

func readTrimmed(p string) string {
	data, err := os.ReadFile(p)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}
