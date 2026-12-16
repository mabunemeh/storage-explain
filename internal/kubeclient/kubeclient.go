package kubeclient

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

// ErrNotFound indicates the requested Kubernetes object does not exist.
var ErrNotFound = errors.New("resource not found")

// Client performs read-only lookups of Kubernetes/OpenShift storage resources.
type Client interface {
	Source() string
	GetPVC(ctx context.Context, namespace, name string) (PVC, error)
	GetPV(ctx context.Context, name string) (PV, error)
	GetStorageClass(ctx context.Context, name string) (StorageClass, error)
	ListVolumeAttachments(ctx context.Context) ([]VolumeAttachment, error)
	ListPods(ctx context.Context, namespace string) ([]Pod, error)
}

// Options configures live CLI or offline fixture client construction.
type Options struct {
	Root       string // If set, read JSON fixtures from <root>/k8s/...
	KubeClient string // Optional override: "oc" or "kubectl"
	Context    string // Optional kubeconfig context
	Kubeconfig string // Optional kubeconfig file path
}

// New returns an offline fixture client when opts.Root != "", or a read-only
// oc/kubectl CLI client otherwise.
func New(opts Options) (Client, error) {
	if opts.Root != "" {
		return &FixtureClient{root: opts.Root}, nil
	}
	return NewExecClient(opts.KubeClient, opts.Context, opts.Kubeconfig)
}

// --- Minimal Kubernetes API resource schemas ---

type ObjectMeta struct {
	Name        string            `json:"name"`
	Namespace   string            `json:"namespace,omitempty"`
	UID         string            `json:"uid,omitempty"`
	Annotations map[string]string `json:"annotations,omitempty"`
	Labels      map[string]string `json:"labels,omitempty"`
}

type PVC struct {
	Metadata ObjectMeta `json:"metadata"`
	Spec     PVCSpec    `json:"spec"`
	Status   PVCStatus  `json:"status"`
}

type PVCSpec struct {
	VolumeName       string       `json:"volumeName,omitempty"`
	StorageClassName *string      `json:"storageClassName,omitempty"`
	AccessModes      []string     `json:"accessModes,omitempty"`
	VolumeMode       string       `json:"volumeMode,omitempty"`
	Resources        PVCResources `json:"resources,omitempty"`
}

type PVCResources struct {
	Requests map[string]string `json:"requests,omitempty"`
}

type PVCStatus struct {
	Phase       string            `json:"phase,omitempty"`
	AccessModes []string          `json:"accessModes,omitempty"`
	Capacity    map[string]string `json:"capacity,omitempty"`
	Conditions  []PVCCondition    `json:"conditions,omitempty"`
}

type PVCCondition struct {
	Type    string `json:"type"`
	Status  string `json:"status"`
	Reason  string `json:"reason,omitempty"`
	Message string `json:"message,omitempty"`
}

type PV struct {
	Metadata ObjectMeta `json:"metadata"`
	Spec     PVSpec     `json:"spec"`
	Status   PVStatus   `json:"status"`
}

type PVSpec struct {
	Capacity                      map[string]string `json:"capacity,omitempty"`
	AccessModes                   []string          `json:"accessModes,omitempty"`
	VolumeMode                    string            `json:"volumeMode,omitempty"`
	PersistentVolumeReclaimPolicy string            `json:"persistentVolumeReclaimPolicy,omitempty"`
	StorageClassName              string            `json:"storageClassName,omitempty"`
	MountOptions                  []string          `json:"mountOptions,omitempty"`
	ClaimRef                      *ClaimRef         `json:"claimRef,omitempty"`
	CSI                           *CSIVolumeSource  `json:"csi,omitempty"`
	Local                         *LocalSource      `json:"local,omitempty"`
	NFS                           *NFSSource        `json:"nfs,omitempty"`
	HostPath                      *HostPathSource   `json:"hostPath,omitempty"`
}

type ClaimRef struct {
	Namespace string `json:"namespace,omitempty"`
	Name      string `json:"name,omitempty"`
	UID       string `json:"uid,omitempty"`
}

type CSIVolumeSource struct {
	Driver           string            `json:"driver"`
	VolumeHandle     string            `json:"volumeHandle"`
	FSType           string            `json:"fsType,omitempty"`
	ReadOnly         bool              `json:"readOnly,omitempty"`
	VolumeAttributes map[string]string `json:"volumeAttributes,omitempty"`
}

type LocalSource struct {
	Path string `json:"path"`
}

type NFSSource struct {
	Server string `json:"server"`
	Path   string `json:"path"`
}

type HostPathSource struct {
	Path string `json:"path"`
}

type PVStatus struct {
	Phase   string `json:"phase,omitempty"`
	Reason  string `json:"reason,omitempty"`
	Message string `json:"message,omitempty"`
}

type StorageClass struct {
	Metadata             ObjectMeta        `json:"metadata"`
	Provisioner          string            `json:"provisioner"`
	ReclaimPolicy        string            `json:"reclaimPolicy,omitempty"`
	VolumeBindingMode    string            `json:"volumeBindingMode,omitempty"`
	AllowVolumeExpansion *bool             `json:"allowVolumeExpansion,omitempty"`
	Parameters           map[string]string `json:"parameters,omitempty"`
	MountOptions         []string          `json:"mountOptions,omitempty"`
}

type VolumeAttachment struct {
	Metadata ObjectMeta             `json:"metadata"`
	Spec     VolumeAttachmentSpec   `json:"spec"`
	Status   VolumeAttachmentStatus `json:"status"`
}

type VolumeAttachmentSpec struct {
	Attacher string                 `json:"attacher"`
	NodeName string                 `json:"nodeName"`
	Source   VolumeAttachmentSource `json:"source"`
}

type VolumeAttachmentSource struct {
	PersistentVolumeName string `json:"persistentVolumeName,omitempty"`
}

type VolumeAttachmentStatus struct {
	Attached    bool         `json:"attached"`
	AttachError *VolumeError `json:"attachError,omitempty"`
	DetachError *VolumeError `json:"detachError,omitempty"`
}

type VolumeError struct {
	Message string `json:"message,omitempty"`
}

type Pod struct {
	Metadata ObjectMeta `json:"metadata"`
	Spec     PodSpec    `json:"spec"`
	Status   PodStatus  `json:"status"`
}

type PodSpec struct {
	NodeName        string              `json:"nodeName,omitempty"`
	SecurityContext *PodSecurityContext `json:"securityContext,omitempty"`
	Volumes         []PodVolume         `json:"volumes,omitempty"`
	Containers      []PodContainer      `json:"containers,omitempty"`
	InitContainers  []PodContainer      `json:"initContainers,omitempty"`
}

type PodSecurityContext struct {
	FSGroup             *int64          `json:"fsGroup,omitempty"`
	FSGroupChangePolicy string          `json:"fsGroupChangePolicy,omitempty"`
	SELinuxOptions      *SELinuxOptions `json:"seLinuxOptions,omitempty"`
}

type SELinuxOptions struct {
	Level string `json:"level,omitempty"`
}

type PodVolume struct {
	Name                  string          `json:"name"`
	PersistentVolumeClaim *PVCVolumeMount `json:"persistentVolumeClaim,omitempty"`
}

type PVCVolumeMount struct {
	ClaimName string `json:"claimName"`
	ReadOnly  bool   `json:"readOnly,omitempty"`
}

type PodContainer struct {
	Name         string        `json:"name"`
	VolumeMounts []VolumeMount `json:"volumeMounts,omitempty"`
}

type VolumeMount struct {
	Name      string `json:"name"`
	MountPath string `json:"mountPath"`
	SubPath   string `json:"subPath,omitempty"`
	ReadOnly  bool   `json:"readOnly,omitempty"`
}

type PodStatus struct {
	Phase string `json:"phase,omitempty"`
}

// --- Live CLI client (oc / kubectl) ---

// ExecClient queries a live cluster read-only using oc or kubectl.
type ExecClient struct {
	bin        string
	name       string
	kubeCtx    string
	kubeconfig string
}

// NewExecClient locates oc (preferred for OpenShift) or kubectl.
func NewExecClient(preferred, kubeCtx, kubeconfig string) (*ExecClient, error) {
	var candidates []string
	if preferred != "" {
		if preferred != "oc" && preferred != "kubectl" {
			return nil, fmt.Errorf("unsupported --kube-client %q (expected oc or kubectl)", preferred)
		}
		candidates = []string{preferred}
	} else {
		candidates = []string{"oc", "kubectl"}
	}

	for _, c := range candidates {
		if bin, err := exec.LookPath(c); err == nil {
			return &ExecClient{
				bin:        bin,
				name:       c,
				kubeCtx:    kubeCtx,
				kubeconfig: kubeconfig,
			}, nil
		}
	}
	return nil, fmt.Errorf("neither oc nor kubectl found in PATH (use --root for offline fixtures)")
}

func (c *ExecClient) Source() string { return c.name }

func (c *ExecClient) runGet(ctx context.Context, args ...string) ([]byte, error) {
	full := make([]string, 0, len(args)+6)
	if c.kubeconfig != "" {
		full = append(full, "--kubeconfig", c.kubeconfig)
	}
	if c.kubeCtx != "" {
		full = append(full, "--context", c.kubeCtx)
	}
	full = append(full, "get")
	full = append(full, args...)
	full = append(full, "-o", "json")

	cmd := exec.CommandContext(ctx, c.bin, full...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if strings.Contains(msg, "NotFound") || strings.Contains(strings.ToLower(msg), "not found") {
			return nil, fmt.Errorf("%w: %s", ErrNotFound, msg)
		}
		if msg != "" {
			return nil, fmt.Errorf("%s %s: %s", c.name, strings.Join(args, " "), msg)
		}
		return nil, fmt.Errorf("%s %s: %w", c.name, strings.Join(args, " "), err)
	}
	return stdout.Bytes(), nil
}

func (c *ExecClient) GetPVC(ctx context.Context, namespace, name string) (PVC, error) {
	args := []string{"pvc", name}
	if namespace != "" {
		args = append([]string{"-n", namespace}, args...)
	}
	raw, err := c.runGet(ctx, args...)
	if err != nil {
		return PVC{}, err
	}
	var obj PVC
	if err := json.Unmarshal(raw, &obj); err != nil {
		return PVC{}, fmt.Errorf("parse pvc json: %w", err)
	}
	return obj, nil
}

func (c *ExecClient) GetPV(ctx context.Context, name string) (PV, error) {
	raw, err := c.runGet(ctx, "pv", name)
	if err != nil {
		return PV{}, err
	}
	var obj PV
	if err := json.Unmarshal(raw, &obj); err != nil {
		return PV{}, fmt.Errorf("parse pv json: %w", err)
	}
	return obj, nil
}

func (c *ExecClient) GetStorageClass(ctx context.Context, name string) (StorageClass, error) {
	raw, err := c.runGet(ctx, "storageclass", name)
	if err != nil {
		return StorageClass{}, err
	}
	var obj StorageClass
	if err := json.Unmarshal(raw, &obj); err != nil {
		return StorageClass{}, fmt.Errorf("parse storageclass json: %w", err)
	}
	return obj, nil
}

func (c *ExecClient) ListVolumeAttachments(ctx context.Context) ([]VolumeAttachment, error) {
	raw, err := c.runGet(ctx, "volumeattachments")
	if err != nil {
		return nil, err
	}
	return unmarshalList[VolumeAttachment](raw)
}

func (c *ExecClient) ListPods(ctx context.Context, namespace string) ([]Pod, error) {
	args := []string{"pods"}
	if namespace != "" {
		args = append([]string{"-n", namespace}, args...)
	}
	raw, err := c.runGet(ctx, args...)
	if err != nil {
		return nil, err
	}
	return unmarshalList[Pod](raw)
}

// --- Offline Fixture Client ---

// FixtureClient loads captured Kubernetes JSON resources from <root>/k8s/.
type FixtureClient struct {
	root string
}

func (f *FixtureClient) Source() string { return "fixture" }

func (f *FixtureClient) GetPVC(_ context.Context, namespace, name string) (PVC, error) {
	candidates := []string{}
	if namespace != "" {
		candidates = append(candidates, filepath.Join(f.root, "k8s", "pvcs", namespace, name+".json"))
	} else {
		candidates = append(candidates, filepath.Join(f.root, "k8s", "pvcs", "default", name+".json"))
	}
	candidates = append(candidates, filepath.Join(f.root, "k8s", "pvc.json"))

	raw, pathUsed, err := readFirstExisting(candidates)
	if err != nil {
		return PVC{}, err
	}
	var obj PVC
	if err := json.Unmarshal(raw, &obj); err != nil {
		return PVC{}, fmt.Errorf("parse %s: %w", pathUsed, err)
	}
	if obj.Metadata.Name != "" && obj.Metadata.Name != name {
		return PVC{}, fmt.Errorf("%w: pvc %q (fixture contains %q)", ErrNotFound, name, obj.Metadata.Name)
	}
	if namespace != "" && obj.Metadata.Namespace != "" && obj.Metadata.Namespace != namespace {
		return PVC{}, fmt.Errorf("%w: pvc %s/%s (fixture contains %s/%s)", ErrNotFound, namespace, name, obj.Metadata.Namespace, obj.Metadata.Name)
	}
	return obj, nil
}

func (f *FixtureClient) GetPV(_ context.Context, name string) (PV, error) {
	candidates := []string{
		filepath.Join(f.root, "k8s", "pvs", name+".json"),
		filepath.Join(f.root, "k8s", "pv.json"),
	}
	raw, pathUsed, err := readFirstExisting(candidates)
	if err != nil {
		return PV{}, err
	}
	var obj PV
	if err := json.Unmarshal(raw, &obj); err != nil {
		return PV{}, fmt.Errorf("parse %s: %w", pathUsed, err)
	}
	if obj.Metadata.Name != "" && obj.Metadata.Name != name {
		return PV{}, fmt.Errorf("%w: pv %q (fixture contains %q)", ErrNotFound, name, obj.Metadata.Name)
	}
	return obj, nil
}

func (f *FixtureClient) GetStorageClass(_ context.Context, name string) (StorageClass, error) {
	candidates := []string{
		filepath.Join(f.root, "k8s", "storageclasses", name+".json"),
		filepath.Join(f.root, "k8s", "storageclass.json"),
	}
	raw, pathUsed, err := readFirstExisting(candidates)
	if err != nil {
		return StorageClass{}, err
	}
	var obj StorageClass
	if err := json.Unmarshal(raw, &obj); err != nil {
		return StorageClass{}, fmt.Errorf("parse %s: %w", pathUsed, err)
	}
	if obj.Metadata.Name != "" && obj.Metadata.Name != name {
		return StorageClass{}, fmt.Errorf("%w: storageclass %q (fixture contains %q)", ErrNotFound, name, obj.Metadata.Name)
	}
	return obj, nil
}

func (f *FixtureClient) ListVolumeAttachments(_ context.Context) ([]VolumeAttachment, error) {
	p := filepath.Join(f.root, "k8s", "volumeattachments.json")
	raw, err := os.ReadFile(p)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("%w: %s", ErrNotFound, p)
		}
		return nil, err
	}
	return unmarshalList[VolumeAttachment](raw)
}

func (f *FixtureClient) ListPods(_ context.Context, namespace string) ([]Pod, error) {
	candidates := []string{}
	if namespace != "" {
		candidates = append(candidates, filepath.Join(f.root, "k8s", "pods", namespace+".json"))
	}
	candidates = append(candidates, filepath.Join(f.root, "k8s", "pods.json"))
	raw, _, err := readFirstExisting(candidates)
	if err != nil {
		return nil, err
	}
	return unmarshalList[Pod](raw)
}

func readFirstExisting(paths []string) ([]byte, string, error) {
	slashPaths := make([]string, 0, len(paths))
	for _, p := range paths {
		slashPaths = append(slashPaths, filepath.ToSlash(p))
		raw, err := os.ReadFile(p)
		if err == nil {
			return raw, filepath.ToSlash(p), nil
		}
		if !errors.Is(err, os.ErrNotExist) {
			return nil, filepath.ToSlash(p), err
		}
	}
	return nil, "", fmt.Errorf("%w: checked %s", ErrNotFound, strings.Join(slashPaths, ", "))
}

func unmarshalList[T any](raw []byte) ([]T, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil, nil
	}
	if trimmed[0] == '[' {
		var items []T
		if err := json.Unmarshal(trimmed, &items); err != nil {
			return nil, err
		}
		return items, nil
	}
	var wrapper struct {
		Items []T `json:"items"`
	}
	if err := json.Unmarshal(trimmed, &wrapper); err != nil {
		return nil, err
	}
	return wrapper.Items, nil
}

// ParseQuantity converts a Kubernetes storage quantity string (e.g. "50Gi",
// "500Mi", "10G", "1Ti", "1073741824") into exact bytes.
func ParseQuantity(q string) (uint64, bool) {
	s := strings.TrimSpace(q)
	if s == "" {
		return 0, false
	}

	// Split numeric prefix from unit suffix.
	idx := 0
	for idx < len(s) && ((s[idx] >= '0' && s[idx] <= '9') || s[idx] == '.') {
		idx++
	}
	if idx == 0 {
		return 0, false
	}
	numStr := s[:idx]
	unit := s[idx:]

	multipliers := map[string]float64{
		"":   1,
		"Ki": 1024,
		"Mi": 1024 * 1024,
		"Gi": 1024 * 1024 * 1024,
		"Ti": 1024 * 1024 * 1024 * 1024,
		"Pi": 1024 * 1024 * 1024 * 1024 * 1024,
		"Ei": 1024 * 1024 * 1024 * 1024 * 1024 * 1024,
		"k":  1e3,
		"K":  1e3,
		"M":  1e6,
		"G":  1e9,
		"T":  1e12,
		"P":  1e15,
		"E":  1e18,
	}
	mult, ok := multipliers[unit]
	if !ok {
		return 0, false
	}

	if !strings.Contains(numStr, ".") {
		n, err := strconv.ParseUint(numStr, 10, 64)
		if err != nil {
			return 0, false
		}
		// Use integer multiplication for exactness when possible.
		if unit == "" {
			return n, true
		}
		res := float64(n) * mult
		if res > float64(math.MaxUint64) {
			return 0, false
		}
		return uint64(math.Round(res)), true
	}

	f, err := strconv.ParseFloat(numStr, 64)
	if err != nil || f < 0 {
		return 0, false
	}
	res := f * mult
	if res > float64(math.MaxUint64) {
		return 0, false
	}
	return uint64(math.Round(res)), true
}
