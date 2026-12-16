package kubelet

import (
	"encoding/json"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/mabunemeh/storage-explain/internal/model"
)

// volData mirrors kubelet's CSI vol_data.json written alongside mount and globalmount.
type volData struct {
	SpecVolID    string `json:"specVolID"`
	SpecName     string `json:"specName"`
	VolumeHandle string `json:"volumeHandle"`
	DriverName   string `json:"driverName"`
	NodeName     string `json:"nodeName"`
	AttachmentID string `json:"attachmentID"`
	DriverMode   string `json:"driverMode"`
}

// Inspect checks whether mountPoint belongs to a Kubernetes/OpenShift kubelet
// volume layout, reads vol_data.json if applicable under root, and correlates
// the volume metadata with the resolved block stack. Returns nil when mountPoint
// is not a kubelet volume path.
func Inspect(root, mountPoint, fsType string, bs model.BlockStack) *model.KubernetesInfo {
	cleanMP := path.Clean(mountPoint)

	info, volDir := parseKubeletPath(cleanMP)
	if info == nil {
		return nil
	}

	if info.VolumePlugin == "empty-dir" {
		if fsType == "tmpfs" {
			info.Medium = "memory"
		} else {
			info.Medium = "disk"
		}
	}

	if info.VolumePlugin == "csi" && volDir != "" {
		readVolData(root, volDir, info)
	}

	if info.CSIDriver != "" {
		info.DriverHint = DescribeDriver(info.CSIDriver)
	}

	if bs.Status == model.BlockStackOK {
		dev, reason := correlateBlockStack(info, bs)
		info.MatchedDevice = dev
		info.MatchReason = reason
	}

	return info
}

// parseKubeletPath recognizes standard kubelet pod volume and CSI globalmount paths:
//   - <kubelet>/pods/<pod-uid>/volumes/kubernetes.io~<plugin>/<vol-name>[/mount]
//   - <kubelet>/plugins/kubernetes.io/csi/<driver>/<hash>/globalmount
func parseKubeletPath(cleanMP string) (*model.KubernetesInfo, string) {
	parts := strings.Split(strings.TrimPrefix(cleanMP, "/"), "/")

	// Pattern 1: .../pods/<pod-uid>/volumes/kubernetes.io~<plugin>/<vol-name>[/mount]
	for i := 0; i+4 < len(parts); i++ {
		if parts[i] == "pods" && parts[i+2] == "volumes" && strings.HasPrefix(parts[i+3], "kubernetes.io~") {
			podUID := parts[i+1]
			plugin := strings.TrimPrefix(parts[i+3], "kubernetes.io~")
			volName := parts[i+4]
			if podUID == "" || plugin == "" || volName == "" {
				continue
			}

			info := &model.KubernetesInfo{
				Scope:        "pod_volume",
				VolumePlugin: plugin,
				PodUID:       podUID,
				VolumeName:   volName,
			}

			if plugin == "csi" || plugin == "local-volume" {
				info.PVName = volName
			}

			// Directory containing vol_data.json is .../<plugin>/<vol-name>.
			volDir := "/" + strings.Join(parts[:i+5], "/")
			return info, volDir
		}
	}

	// Pattern 2: .../plugins/kubernetes.io/csi/<driver>/<hash>/globalmount
	for i := 0; i+5 < len(parts); i++ {
		if parts[i] == "plugins" && parts[i+1] == "kubernetes.io" && parts[i+2] == "csi" && parts[i+5] == "globalmount" {
			driver := parts[i+3]
			if driver == "" || driver == "volumeDevices" {
				continue
			}
			info := &model.KubernetesInfo{
				Scope:        "csi_globalmount",
				VolumePlugin: "csi",
				CSIDriver:    driver,
			}
			volDir := "/" + strings.Join(parts[:i+5], "/")
			return info, volDir
		}
	}

	return nil, ""
}

func readVolData(root, volDir string, info *model.KubernetesInfo) {
	volDataPath := joinUnderRoot(root, path.Join(volDir, "vol_data.json"))
	raw, err := os.ReadFile(volDataPath)
	if err != nil {
		info.VolDataRead = false
		info.VolDataError = fmt.Sprintf("read vol_data.json: %v", err)
		return
	}

	var vd volData
	if err := json.Unmarshal(raw, &vd); err != nil {
		info.VolDataRead = false
		info.VolDataError = fmt.Sprintf("parse vol_data.json: %v", err)
		return
	}

	info.VolDataRead = true
	if vd.DriverName != "" {
		info.CSIDriver = vd.DriverName
	}
	if vd.VolumeHandle != "" {
		info.VolumeHandle = vd.VolumeHandle
	}
	if vd.SpecVolID != "" {
		info.PVName = vd.SpecVolID
	} else if vd.SpecName != "" && info.PVName == "" {
		info.PVName = vd.SpecName
	}
	if vd.DriverMode != "" {
		info.DriverMode = vd.DriverMode
	}
	if vd.NodeName != "" {
		info.NodeName = vd.NodeName
	}
	if vd.AttachmentID != "" {
		info.AttachmentID = vd.AttachmentID
	}
}

func joinUnderRoot(root, posixPath string) string {
	if root == "" {
		return posixPath
	}
	trimmed := strings.TrimLeft(posixPath, "/")
	return filepath.Join(root, filepath.FromSlash(trimmed))
}

// DescribeDriver returns a human-readable hint for well-known CSI drivers.
func DescribeDriver(driver string) string {
	switch driver {
	case "openshift-storage.rbd.csi.ceph.com":
		return "Ceph RBD / OpenShift ODF"
	case "rbd.csi.ceph.com":
		return "Ceph RBD / Ceph-CSI"
	case "openshift-storage.cephfs.csi.ceph.com":
		return "CephFS / OpenShift ODF"
	case "cephfs.csi.ceph.com":
		return "CephFS / Ceph-CSI"
	case "cinder.csi.openstack.org":
		return "OpenStack Cinder CSI"
	case "manila.csi.openstack.org":
		return "OpenStack Manila CSI"
	case "topolvm.io", "topolvm.cybozu.com", "lvms.openshift.io":
		return "OpenShift LVMS / TopoLVM"
	case "ebs.csi.aws.com":
		return "AWS EBS CSI"
	case "pd.csi.storage.gke.io":
		return "GKE Persistent Disk CSI"
	case "disk.csi.azure.com":
		return "Azure Disk CSI"
	case "csi.vsphere.vmware.com":
		return "VMware vSphere CSI"
	}
	switch {
	case strings.Contains(driver, "rbd.csi.ceph.com"):
		return "Ceph RBD / Ceph-CSI"
	case strings.Contains(driver, "cephfs.csi.ceph.com"):
		return "CephFS / Ceph-CSI"
	default:
		return ""
	}
}

func correlateBlockStack(info *model.KubernetesInfo, bs model.BlockStack) (deviceName, reason string) {
	handle := info.VolumeHandle
	pvName := info.PVName

	for _, dev := range bs.Devices {
		// 1. Ceph RBD: /sys/bus/rbd/devices/<id>/name is typically "csi-vol-<uuid>"
		// while Ceph-CSI volumeHandle ends with "<uuid>".
		if dev.RBD != nil && dev.RBD.Image != "" && handle != "" {
			if dev.RBD.Image == handle {
				return dev.Name, "rbd image matches volume_handle"
			}
			imgUUID := strings.TrimPrefix(dev.RBD.Image, "csi-vol-")
			if len(imgUUID) >= 8 && strings.HasSuffix(handle, imgUUID) {
				return dev.Name, "rbd image UUID matches volume_handle"
			}
		}

		// 2. OpenStack Cinder VirtIO: KVM/QEMU exposes the first 20 chars of the
		// Cinder volume UUID in /sys/block/vd*/serial.
		if dev.Serial != "" && handle != "" && len(dev.Serial) >= 8 {
			if handle == dev.Serial {
				return dev.Name, "device serial matches volume_handle"
			}
			if strings.HasPrefix(handle, dev.Serial) {
				return dev.Name, "virtio/disk serial prefix matches volume_handle"
			}
		}

		// 3. OpenShift LVMS / TopoLVM: LVM logical volume name matches volumeHandle or PV name.
		if dev.DM != nil && dev.DM.LV != "" {
			if handle != "" && (dev.DM.LV == handle || strings.Contains(dev.DM.LV, handle)) {
				return dev.Name, "LVM LV matches volume_handle"
			}
			if pvName != "" && dev.DM.LV == pvName {
				return dev.Name, "LVM LV matches pv_name"
			}
		}
	}

	return "", ""
}
