package blockstack

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/mabunemeh/storage-explain/internal/model"
)

func TestResolveNotApplicableForMajorZero(t *testing.T) {
	bs := Resolve(t.TempDir(), 0, 25, "tmpfs")
	if bs.Status != model.BlockStackNotApplicable {
		t.Fatalf("status = %q, want %q", bs.Status, model.BlockStackNotApplicable)
	}
}

func TestResolveSourceErrorWhenSysMissing(t *testing.T) {
	bs := Resolve(t.TempDir(), 253, 16, "/dev/vdb")
	if bs.Status != model.BlockStackSourceError {
		t.Fatalf("status = %q, want %q", bs.Status, model.BlockStackSourceError)
	}
}

func TestResolveLVMOverLUKSOverMDRaid(t *testing.T) {
	root := t.TempDir()

	// Top device: dm-1 (LVM vg--data / pg--vol) -> slave dm-0
	writeSys(t, root, "sys/dev/block/253:1/uevent", "MAJOR=253\nMINOR=1\nDEVNAME=dm-1\nDEVTYPE=disk\n")
	writeSys(t, root, "sys/dev/block/253:1/dev", "253:1\n")
	writeSys(t, root, "sys/dev/block/253:1/size", "209715200\n") // 100 GiB
	writeSys(t, root, "sys/dev/block/253:1/ro", "0\n")
	writeSys(t, root, "sys/dev/block/253:1/dm/name", "vg--data-pg--vol\n")
	writeSys(t, root, "sys/dev/block/253:1/dm/uuid", "LVM-abc123\n")
	mkdirSys(t, root, "sys/dev/block/253:1/slaves/dm-0")

	// Layer 2: dm-0 (LUKS crypt_data) -> slave md0
	writeSys(t, root, "sys/block/dm-0/uevent", "MAJOR=253\nMINOR=0\nDEVNAME=dm-0\nDEVTYPE=disk\n")
	writeSys(t, root, "sys/block/dm-0/dev", "253:0\n")
	writeSys(t, root, "sys/block/dm-0/size", "209715200\n")
	writeSys(t, root, "sys/block/dm-0/ro", "0\n")
	writeSys(t, root, "sys/block/dm-0/dm/name", "crypt_data\n")
	writeSys(t, root, "sys/block/dm-0/dm/uuid", "CRYPT-LUKS2-999\n")
	mkdirSys(t, root, "sys/block/dm-0/slaves/md0")

	// Layer 3: md0 (RAID1 degraded) -> slaves sda1, sdb1
	writeSys(t, root, "sys/block/md0/uevent", "MAJOR=9\nMINOR=0\nDEVNAME=md0\nDEVTYPE=disk\n")
	writeSys(t, root, "sys/block/md0/dev", "9:0\n")
	writeSys(t, root, "sys/block/md0/size", "209715200\n")
	writeSys(t, root, "sys/block/md0/ro", "0\n")
	writeSys(t, root, "sys/block/md0/md/level", "raid1\n")
	writeSys(t, root, "sys/block/md0/md/raid_disks", "2\n")
	writeSys(t, root, "sys/block/md0/md/degraded", "1\n")
	writeSys(t, root, "sys/block/md0/md/sync_action", "recover\n")
	writeSys(t, root, "sys/block/md0/md/array_state", "clean\n")
	mkdirSys(t, root, "sys/block/md0/slaves/sda1")
	mkdirSys(t, root, "sys/block/md0/slaves/sdb1")

	// Layer 4: partitions sda1, sdb1 -> parent disks sda, sdb
	for _, p := range []struct{ name, majmin string }{{"sda1", "8:1"}, {"sdb1", "8:17"}} {
		writeSys(t, root, "sys/class/block/"+p.name+"/uevent", "DEVNAME="+p.name+"\nDEVTYPE=partition\n")
		writeSys(t, root, "sys/class/block/"+p.name+"/dev", p.majmin+"\n")
		writeSys(t, root, "sys/class/block/"+p.name+"/partition", "1\n")
		writeSys(t, root, "sys/class/block/"+p.name+"/size", "209715200\n")
	}

	// Layer 5: physical disks sda, sdb
	for _, d := range []struct{ name, majmin string }{{"sda", "8:0"}, {"sdb", "8:16"}} {
		writeSys(t, root, "sys/block/"+d.name+"/uevent", "DEVNAME="+d.name+"\nDEVTYPE=disk\n")
		writeSys(t, root, "sys/block/"+d.name+"/dev", d.majmin+"\n")
		writeSys(t, root, "sys/block/"+d.name+"/size", "209715200\n")
		writeSys(t, root, "sys/block/"+d.name+"/queue/rotational", "1\n")
		writeSys(t, root, "sys/block/"+d.name+"/queue/scheduler", "[mq-deadline] none\n")
		writeSys(t, root, "sys/block/"+d.name+"/device/model", "QEMU HARDDISK  \n")
	}

	bs := Resolve(root, 253, 1, "/dev/mapper/vg--data-pg--vol")
	if bs.Status != model.BlockStackOK {
		t.Fatalf("status = %q (%s), want ok", bs.Status, bs.Reason)
	}
	if bs.RootDevice != "dm-1" {
		t.Fatalf("RootDevice = %q, want dm-1", bs.RootDevice)
	}
	if len(bs.Devices) != 7 {
		t.Fatalf("got %d devices, want 7: %+v", len(bs.Devices), bs.Devices)
	}

	dm1 := bs.Devices[0]
	if dm1.Kind != "lvm" || dm1.DM == nil || dm1.DM.VG != "vg-data" || dm1.DM.LV != "pg-vol" {
		t.Fatalf("unexpected LVM device: %+v", dm1)
	}
	dm0 := bs.Devices[1]
	if dm0.Kind != "luks" || dm0.DM == nil || dm0.DM.Name != "crypt_data" {
		t.Fatalf("unexpected LUKS device: %+v", dm0)
	}
	md0 := bs.Devices[2]
	if md0.Kind != "mdraid" || md0.MD == nil || md0.MD.Level != "raid1" || md0.MD.Degraded == nil || *md0.MD.Degraded != 1 {
		t.Fatalf("unexpected MD RAID device: %+v", md0)
	}
	sda := bs.Devices[5]
	if sda.Name != "sda" || sda.Kind != "disk" || sda.Scheduler != "mq-deadline" || sda.Model != "QEMU HARDDISK" {
		t.Fatalf("unexpected disk sda: %+v", sda)
	}
}

func TestResolveCephRBD(t *testing.T) {
	root := t.TempDir()
	writeSys(t, root, "sys/dev/block/252:0/uevent", "MAJOR=252\nMINOR=0\nDEVNAME=rbd0\nDEVTYPE=disk\n")
	writeSys(t, root, "sys/dev/block/252:0/dev", "252:0\n")
	writeSys(t, root, "sys/dev/block/252:0/size", "104857600\n") // 50 GiB
	writeSys(t, root, "sys/dev/block/252:0/queue/rotational", "0\n")
	writeSys(t, root, "sys/bus/rbd/devices/0/pool", "ocs-storagecluster-cephblockpool\n")
	writeSys(t, root, "sys/bus/rbd/devices/0/name", "csi-vol-8a3f1120\n")
	writeSys(t, root, "sys/bus/rbd/devices/0/cluster_fsid", "d2f1a8b0-1111-2222-3333-444455556666\n")

	bs := Resolve(root, 252, 0, "/dev/rbd0")
	if bs.Status != model.BlockStackOK || len(bs.Devices) != 1 {
		t.Fatalf("unexpected RBD stack: %+v", bs)
	}
	d := bs.Devices[0]
	if d.Kind != "rbd" || d.RBD == nil || d.RBD.Pool != "ocs-storagecluster-cephblockpool" || d.RBD.Image != "csi-vol-8a3f1120" {
		t.Fatalf("unexpected RBD metadata: %+v", d)
	}
}

func TestResolvePortableUnderscoreDevDir(t *testing.T) {
	root := t.TempDir()
	writeSys(t, root, "sys/dev/block/253_16/uevent", "MAJOR=253\nMINOR=16\nDEVNAME=vdb\nDEVTYPE=disk\n")
	writeSys(t, root, "sys/dev/block/253_16/dev", "253:16\n")
	writeSys(t, root, "sys/dev/block/253_16/size", "20971520\n")
	writeSys(t, root, "sys/dev/block/253_16/serial", "9f2c8a10-4b3e-41d2-8\n")

	bs := Resolve(root, 253, 16, "/dev/vdb")
	if bs.Status != model.BlockStackOK || len(bs.Devices) != 1 || bs.Devices[0].Kind != "virtio" {
		t.Fatalf("unexpected portable VirtIO stack: %+v", bs)
	}
	if bs.Devices[0].Serial != "9f2c8a10-4b3e-41d2-8" {
		t.Fatalf("Serial = %q, want 9f2c8a10-4b3e-41d2-8", bs.Devices[0].Serial)
	}
}

func TestHelpers(t *testing.T) {
	vg, lv := parseLVMName("vg--prod-app--data")
	if vg != "vg-prod" || lv != "app-data" {
		t.Errorf("parseLVMName = (%q, %q), want (vg-prod, app-data)", vg, lv)
	}

	partTests := map[string]string{
		"sda1":      "sda",
		"vdb2":      "vdb",
		"nvme0n1p2": "nvme0n1",
		"mmcblk0p1": "mmcblk0",
		"rbd0p1":    "rbd0",
		"loop0p3":   "loop0",
		"md0p1":     "md0",
	}
	for in, want := range partTests {
		if got := parentDiskName(in); got != want {
			t.Errorf("parentDiskName(%q) = %q, want %q", in, got, want)
		}
	}

	if got := parseScheduler("mq-deadline [none] kyber"); got != "none" {
		t.Errorf("parseScheduler = %q, want none", got)
	}
}

func writeSys(t *testing.T, root, rel, content string) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", p, err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", p, err)
	}
}

func mkdirSys(t *testing.T, root, rel string) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(p, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", p, err)
	}
}
