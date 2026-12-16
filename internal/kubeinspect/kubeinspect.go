package kubeinspect

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/mabunemeh/storage-explain/internal/inspect"
	"github.com/mabunemeh/storage-explain/internal/kubeclient"
	"github.com/mabunemeh/storage-explain/internal/kubelet"
	"github.com/mabunemeh/storage-explain/internal/model"
)

// InspectPVC resolves PVC -> PV -> StorageClass -> VolumeAttachments -> mounting Pods.
func InspectPVC(ctx context.Context, client kubeclient.Client, namespace, name string) (model.ClusterReport, error) {
	if name == "" {
		return model.ClusterReport{}, fmt.Errorf("%w: empty PVC name", inspect.ErrNothingReportable)
	}

	pvc, err := client.GetPVC(ctx, namespace, name)
	if err != nil {
		return model.ClusterReport{}, fmt.Errorf("%w: %v", inspect.ErrNothingReportable, err)
	}

	resolvedNS := pvc.Metadata.Namespace
	if resolvedNS == "" {
		resolvedNS = namespace
	}
	target := name
	if resolvedNS != "" {
		target = resolvedNS + "/" + name
	}

	pvcSummary := summarizePVC(pvc)
	var (
		pvSummary    *model.PVSummary
		scInfo       *model.StorageClassInfo
		attachments  []model.AttachmentInfo
		pods         []model.PodMountInfo
		sourceErrors []model.SourceError
	)

	pvName := pvc.Spec.VolumeName
	scName := pvcStorageClassName(pvc)

	if pvName != "" {
		pv, err := client.GetPV(ctx, pvName)
		if err != nil {
			sourceErrors = append(sourceErrors, model.SourceError{Resource: "pv/" + pvName, Error: err.Error()})
		} else {
			s := summarizePV(pv)
			pvSummary = &s
			if scName == "" {
				scName = pv.Spec.StorageClassName
			}
		}
	}

	if scName != "" {
		sc, err := client.GetStorageClass(ctx, scName)
		if err != nil {
			sourceErrors = append(sourceErrors, model.SourceError{Resource: "storageclass/" + scName, Error: err.Error()})
		} else {
			s := summarizeSC(sc)
			scInfo = &s
		}
	}

	if pvName != "" {
		allAtts, err := client.ListVolumeAttachments(ctx)
		if err != nil {
			if !errors.Is(err, kubeclient.ErrNotFound) {
				sourceErrors = append(sourceErrors, model.SourceError{Resource: "volumeattachments", Error: err.Error()})
			}
		} else {
			attachments = filterAttachments(allAtts, pvName)
		}
	}

	allPods, err := client.ListPods(ctx, resolvedNS)
	if err != nil {
		if !errors.Is(err, kubeclient.ErrNotFound) {
			sourceErrors = append(sourceErrors, model.SourceError{Resource: "pods", Error: err.Error()})
		}
	} else {
		pods = filterPodsForPVC(allPods, pvc.Metadata.Name)
	}

	return buildReport("pvc", target, client.Source(), &pvcSummary, pvSummary, scInfo, attachments, pods, sourceErrors), nil
}

// InspectPV resolves PV -> bound PVC -> StorageClass -> VolumeAttachments -> mounting Pods.
func InspectPV(ctx context.Context, client kubeclient.Client, name string) (model.ClusterReport, error) {
	if name == "" {
		return model.ClusterReport{}, fmt.Errorf("%w: empty PV name", inspect.ErrNothingReportable)
	}

	pv, err := client.GetPV(ctx, name)
	if err != nil {
		return model.ClusterReport{}, fmt.Errorf("%w: %v", inspect.ErrNothingReportable, err)
	}

	pvSummary := summarizePV(pv)
	var (
		pvcSummary   *model.PVCSummary
		scInfo       *model.StorageClassInfo
		attachments  []model.AttachmentInfo
		pods         []model.PodMountInfo
		sourceErrors []model.SourceError
	)

	scName := pv.Spec.StorageClassName

	if pv.Spec.ClaimRef != nil && pv.Spec.ClaimRef.Name != "" {
		pvc, err := client.GetPVC(ctx, pv.Spec.ClaimRef.Namespace, pv.Spec.ClaimRef.Name)
		if err != nil {
			ref := pv.Spec.ClaimRef.Name
			if pv.Spec.ClaimRef.Namespace != "" {
				ref = pv.Spec.ClaimRef.Namespace + "/" + ref
			}
			sourceErrors = append(sourceErrors, model.SourceError{Resource: "pvc/" + ref, Error: err.Error()})
		} else {
			s := summarizePVC(pvc)
			pvcSummary = &s
			if scName == "" {
				scName = pvcStorageClassName(pvc)
			}
		}
	}

	if scName != "" {
		sc, err := client.GetStorageClass(ctx, scName)
		if err != nil {
			sourceErrors = append(sourceErrors, model.SourceError{Resource: "storageclass/" + scName, Error: err.Error()})
		} else {
			s := summarizeSC(sc)
			scInfo = &s
		}
	}

	allAtts, err := client.ListVolumeAttachments(ctx)
	if err != nil {
		if !errors.Is(err, kubeclient.ErrNotFound) {
			sourceErrors = append(sourceErrors, model.SourceError{Resource: "volumeattachments", Error: err.Error()})
		}
	} else {
		attachments = filterAttachments(allAtts, pv.Metadata.Name)
	}

	if pv.Spec.ClaimRef != nil && pv.Spec.ClaimRef.Name != "" {
		allPods, err := client.ListPods(ctx, pv.Spec.ClaimRef.Namespace)
		if err != nil {
			if !errors.Is(err, kubeclient.ErrNotFound) {
				sourceErrors = append(sourceErrors, model.SourceError{Resource: "pods", Error: err.Error()})
			}
		} else {
			pods = filterPodsForPVC(allPods, pv.Spec.ClaimRef.Name)
		}
	}

	return buildReport("pv", name, client.Source(), pvcSummary, &pvSummary, scInfo, attachments, pods, sourceErrors), nil
}

func buildReport(
	kind, target, source string,
	pvc *model.PVCSummary,
	pv *model.PVSummary,
	sc *model.StorageClassInfo,
	attachments []model.AttachmentInfo,
	pods []model.PodMountInfo,
	sourceErrors []model.SourceError,
) model.ClusterReport {
	if attachments == nil {
		attachments = []model.AttachmentInfo{}
	}
	if pods == nil {
		pods = []model.PodMountInfo{}
	}
	if sourceErrors == nil {
		sourceErrors = []model.SourceError{}
	}
	sort.Slice(sourceErrors, func(i, j int) bool {
		return sourceErrors[i].Resource < sourceErrors[j].Resource
	})

	findings := evaluateFindings(pvc, pv, sc, attachments, pods)
	if findings == nil {
		findings = []model.Finding{}
	}
	sort.SliceStable(findings, func(i, j int) bool {
		if findings[i].Severity == findings[j].Severity {
			return false
		}
		return findings[i].Severity == model.SeverityWarn
	})

	var summary model.ClusterSummaryInfo
	summary.SourceErrors = len(sourceErrors)
	for _, f := range findings {
		switch f.Severity {
		case model.SeverityWarn:
			summary.Warnings++
			summary.HasWarnings = true
		case model.SeverityInfo:
			summary.Infos++
		}
	}

	return model.ClusterReport{
		SchemaVersion: model.ClusterSchemaVersion,
		Kind:          kind,
		Target:        target,
		Source:        source,
		PVC:           pvc,
		PV:            pv,
		StorageClass:  sc,
		Attachments:   attachments,
		Pods:          pods,
		SourceErrors:  sourceErrors,
		Findings:      findings,
		Summary:       summary,
	}
}

func evaluateFindings(
	pvc *model.PVCSummary,
	pv *model.PVSummary,
	sc *model.StorageClassInfo,
	attachments []model.AttachmentInfo,
	pods []model.PodMountInfo,
) []model.Finding {
	var out []model.Finding

	// 1. PVC phase & resize conditions.
	if pvc != nil {
		if pvc.Phase != "" && pvc.Phase != "Bound" {
			msg := fmt.Sprintf("PVC %s/%s is in phase %s", pvc.Namespace, pvc.Name, pvc.Phase)
			if pvc.Phase == "Pending" && sc != nil && sc.VolumeBindingMode == "WaitForFirstConsumer" && len(pods) == 0 {
				msg += " (waiting for first consumer pod under WaitForFirstConsumer)"
			}
			out = append(out, model.Finding{
				Code:     "k8s.pvc_not_bound",
				Severity: model.SeverityWarn,
				Message:  msg,
			})
		}

		for _, c := range pvc.Conditions {
			if strings.EqualFold(c.Status, "True") {
				switch c.Type {
				case "FileSystemResizePending":
					msg := "PVC condition FileSystemResizePending is True (waiting for pod restart/remount to resize filesystem)"
					if c.Message != "" {
						msg = fmt.Sprintf("PVC condition FileSystemResizePending is True: %s", c.Message)
					}
					out = append(out, model.Finding{
						Code:     "k8s.resize_pending",
						Severity: model.SeverityWarn,
						Message:  msg,
					})
				case "Resizing":
					msg := "PVC condition Resizing is True (backend volume expansion in progress)"
					if c.Message != "" {
						msg = fmt.Sprintf("PVC condition Resizing is True: %s", c.Message)
					}
					out = append(out, model.Finding{
						Code:     "k8s.resizing",
						Severity: model.SeverityInfo,
						Message:  msg,
					})
				}
			}
		}
	}

	// 2. PV phase.
	if pv != nil && pv.Phase != "" && pv.Phase != "Bound" && pv.Phase != "Available" {
		msg := fmt.Sprintf("PV %s is in phase %s", pv.Name, pv.Phase)
		if pv.Phase == "Released" {
			msg += " (data retained; clear claimRef or recreate PV before rebinding)"
		} else if pv.Message != "" {
			msg += ": " + pv.Message
		}
		out = append(out, model.Finding{
			Code:     "k8s.pv_unhealthy_phase",
			Severity: model.SeverityWarn,
			Message:  msg,
		})
	}

	// 3. StorageClass expansion policy & requested > capacity mismatch.
	if sc != nil && !sc.AllowVolumeExpansion {
		sev := model.SeverityInfo
		msg := fmt.Sprintf("StorageClass %q has allowVolumeExpansion=false (in-place PVC growth is disabled)", sc.Name)
		if pvc != nil && pvc.RequestedBytes != nil && pvc.CapacityBytes != nil && *pvc.RequestedBytes > *pvc.CapacityBytes {
			sev = model.SeverityWarn
			msg = fmt.Sprintf("PVC requests %s (> %s capacity) but StorageClass %q has allowVolumeExpansion=false",
				pvc.Requested, pvc.Capacity, sc.Name)
		}
		out = append(out, model.Finding{
			Code:     "k8s.expansion_disabled",
			Severity: sev,
			Message:  msg,
		})
	}

	// 4. Effective reclaim policy.
	reclaim := ""
	if pv != nil && pv.ReclaimPolicy != "" {
		reclaim = pv.ReclaimPolicy
	} else if sc != nil && sc.ReclaimPolicy != "" {
		reclaim = sc.ReclaimPolicy
	}
	if reclaim == "Delete" {
		out = append(out, model.Finding{
			Code:     "k8s.reclaim_delete",
			Severity: model.SeverityInfo,
			Message:  "effective reclaimPolicy is Delete (deleting the PVC will delete the backing volume)",
		})
	}

	// 5. VolumeAttachment health.
	for _, att := range attachments {
		if !att.Attached || att.AttachError != "" || att.DetachError != "" {
			var details []string
			if !att.Attached {
				details = append(details, "attached=false")
			}
			if att.AttachError != "" {
				details = append(details, "attachError="+att.AttachError)
			}
			if att.DetachError != "" {
				details = append(details, "detachError="+att.DetachError)
			}
			out = append(out, model.Finding{
				Code:     "k8s.attachment_error",
				Severity: model.SeverityWarn,
				Message:  fmt.Sprintf("VolumeAttachment %s on node %s: %s", att.Name, att.NodeName, strings.Join(details, "; ")),
			})
		}
	}

	// 6. ReadWriteOnce multi-node pod conflict.
	if isRWOOnly(pvc, pv) && len(pods) > 1 {
		nodes := make(map[string]bool)
		for _, p := range pods {
			if p.NodeName != "" && p.Phase != "Succeeded" && p.Phase != "Failed" {
				nodes[p.NodeName] = true
			}
		}
		if len(nodes) > 1 {
			nodeList := make([]string, 0, len(nodes))
			for n := range nodes {
				nodeList = append(nodeList, n)
			}
			sort.Strings(nodeList)
			out = append(out, model.Finding{
				Code:     "k8s.multi_attach_rwo",
				Severity: model.SeverityWarn,
				Message:  fmt.Sprintf("ReadWriteOnce volume is referenced by active pods on multiple nodes (%s)", strings.Join(nodeList, ", ")),
			})
		}
	}

	// 7. OpenShift / Kubernetes recursive fsGroup / SELinux relabeling note.
	for _, p := range pods {
		if p.FSGroup != nil && p.FSGroupChangePolicy != "OnRootMismatch" {
			out = append(out, model.Finding{
				Code:     "k8s.openshift_fsgroup_relabel",
				Severity: model.SeverityInfo,
				Message:  fmt.Sprintf("pod %s/%s sets fsGroup=%d without fsGroupChangePolicy=OnRootMismatch (recursive chown/SELinux relabeling may slow startup on large volumes)", p.Namespace, p.Name, *p.FSGroup),
			})
		}
	}

	return out
}

func summarizePVC(p kubeclient.PVC) model.PVCSummary {
	access := p.Status.AccessModes
	if len(access) == 0 {
		access = p.Spec.AccessModes
	}
	if access == nil {
		access = []string{}
	}

	req := p.Spec.Resources.Requests["storage"]
	var reqBytes *uint64
	if b, ok := kubeclient.ParseQuantity(req); ok {
		reqBytes = &b
	}

	capStr := p.Status.Capacity["storage"]
	var capBytes *uint64
	if b, ok := kubeclient.ParseQuantity(capStr); ok {
		capBytes = &b
	}

	var conds []model.PVCCondition
	for _, c := range p.Status.Conditions {
		conds = append(conds, model.PVCCondition{
			Type:    c.Type,
			Status:  c.Status,
			Reason:  c.Reason,
			Message: c.Message,
		})
	}

	return model.PVCSummary{
		Namespace:        p.Metadata.Namespace,
		Name:             p.Metadata.Name,
		UID:              p.Metadata.UID,
		Phase:            p.Status.Phase,
		VolumeName:       p.Spec.VolumeName,
		StorageClassName: pvcStorageClassName(p),
		VolumeMode:       p.Spec.VolumeMode,
		AccessModes:      access,
		Requested:        req,
		RequestedBytes:   reqBytes,
		Capacity:         capStr,
		CapacityBytes:    capBytes,
		Conditions:       conds,
	}
}

func summarizePV(p kubeclient.PV) model.PVSummary {
	access := p.Spec.AccessModes
	if access == nil {
		access = []string{}
	}
	capStr := p.Spec.Capacity["storage"]
	var capBytes *uint64
	if b, ok := kubeclient.ParseQuantity(capStr); ok {
		capBytes = &b
	}

	s := model.PVSummary{
		Name:             p.Metadata.Name,
		UID:              p.Metadata.UID,
		Phase:            p.Status.Phase,
		Reason:           p.Status.Reason,
		Message:          p.Status.Message,
		Capacity:         capStr,
		CapacityBytes:    capBytes,
		AccessModes:      access,
		VolumeMode:       p.Spec.VolumeMode,
		ReclaimPolicy:    p.Spec.PersistentVolumeReclaimPolicy,
		StorageClassName: p.Spec.StorageClassName,
		MountOptions:     p.Spec.MountOptions,
	}
	if p.Spec.ClaimRef != nil {
		s.ClaimNamespace = p.Spec.ClaimRef.Namespace
		s.ClaimName = p.Spec.ClaimRef.Name
	}
	switch {
	case p.Spec.CSI != nil:
		s.BackendKind = "csi"
		s.CSI = &model.PVCSIInfo{
			Driver:       p.Spec.CSI.Driver,
			DriverHint:   kubelet.DescribeDriver(p.Spec.CSI.Driver),
			VolumeHandle: p.Spec.CSI.VolumeHandle,
			FSType:       p.Spec.CSI.FSType,
			ReadOnly:     p.Spec.CSI.ReadOnly,
		}
	case p.Spec.Local != nil:
		s.BackendKind = "local"
		s.LocalPath = p.Spec.Local.Path
	case p.Spec.NFS != nil:
		s.BackendKind = "nfs"
		s.NFSServer = p.Spec.NFS.Server
		s.NFSPath = p.Spec.NFS.Path
	case p.Spec.HostPath != nil:
		s.BackendKind = "hostPath"
		s.LocalPath = p.Spec.HostPath.Path
	}
	return s
}

func summarizeSC(sc kubeclient.StorageClass) model.StorageClassInfo {
	allow := false
	if sc.AllowVolumeExpansion != nil {
		allow = *sc.AllowVolumeExpansion
	}
	return model.StorageClassInfo{
		Name:                 sc.Metadata.Name,
		Provisioner:          sc.Provisioner,
		DriverHint:           kubelet.DescribeDriver(sc.Provisioner),
		ReclaimPolicy:        sc.ReclaimPolicy,
		VolumeBindingMode:    sc.VolumeBindingMode,
		AllowVolumeExpansion: allow,
		MountOptions:         sc.MountOptions,
	}
}

func pvcStorageClassName(p kubeclient.PVC) string {
	if p.Spec.StorageClassName != nil && *p.Spec.StorageClassName != "" {
		return *p.Spec.StorageClassName
	}
	return p.Metadata.Annotations["volume.beta.kubernetes.io/storage-class"]
}

func filterAttachments(atts []kubeclient.VolumeAttachment, pvName string) []model.AttachmentInfo {
	var out []model.AttachmentInfo
	for _, a := range atts {
		if a.Spec.Source.PersistentVolumeName != pvName {
			continue
		}
		info := model.AttachmentInfo{
			Name:     a.Metadata.Name,
			Attacher: a.Spec.Attacher,
			NodeName: a.Spec.NodeName,
			Attached: a.Status.Attached,
		}
		if a.Status.AttachError != nil {
			info.AttachError = a.Status.AttachError.Message
		}
		if a.Status.DetachError != nil {
			info.DetachError = a.Status.DetachError.Message
		}
		out = append(out, info)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Name < out[j].Name
	})
	return out
}

func filterPodsForPVC(pods []kubeclient.Pod, pvcName string) []model.PodMountInfo {
	var out []model.PodMountInfo
	for _, pod := range pods {
		volNames := make(map[string]bool)
		volRO := false
		for _, v := range pod.Spec.Volumes {
			if v.PersistentVolumeClaim != nil && v.PersistentVolumeClaim.ClaimName == pvcName {
				volNames[v.Name] = true
				if v.PersistentVolumeClaim.ReadOnly {
					volRO = true
				}
			}
		}
		if len(volNames) == 0 {
			continue
		}

		pathSet := make(map[string]bool)
		allMountsRO := true
		hasMount := false
		collectMounts := func(containers []kubeclient.PodContainer) {
			for _, c := range containers {
				for _, vm := range c.VolumeMounts {
					if !volNames[vm.Name] {
						continue
					}
					hasMount = true
					mp := vm.MountPath
					if vm.SubPath != "" {
						mp += " (subPath=" + vm.SubPath + ")"
					}
					pathSet[mp] = true
					if !vm.ReadOnly {
						allMountsRO = false
					}
				}
			}
		}
		collectMounts(pod.Spec.Containers)
		collectMounts(pod.Spec.InitContainers)

		paths := make([]string, 0, len(pathSet))
		for mp := range pathSet {
			paths = append(paths, mp)
		}
		sort.Strings(paths)

		pm := model.PodMountInfo{
			Namespace:  pod.Metadata.Namespace,
			Name:       pod.Metadata.Name,
			UID:        pod.Metadata.UID,
			Phase:      pod.Status.Phase,
			NodeName:   pod.Spec.NodeName,
			MountPaths: paths,
			ReadOnly:   volRO || (hasMount && allMountsRO),
		}
		if pod.Spec.SecurityContext != nil {
			pm.FSGroup = pod.Spec.SecurityContext.FSGroup
			pm.FSGroupChangePolicy = pod.Spec.SecurityContext.FSGroupChangePolicy
			if pod.Spec.SecurityContext.SELinuxOptions != nil {
				pm.SELinuxLevel = pod.Spec.SecurityContext.SELinuxOptions.Level
			}
		}
		out = append(out, pm)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Namespace != out[j].Namespace {
			return out[i].Namespace < out[j].Namespace
		}
		return out[i].Name < out[j].Name
	})
	return out
}

func isRWOOnly(pvc *model.PVCSummary, pv *model.PVSummary) bool {
	var modes []string
	if pvc != nil && len(pvc.AccessModes) > 0 {
		modes = pvc.AccessModes
	} else if pv != nil {
		modes = pv.AccessModes
	}
	if len(modes) == 0 {
		return false
	}
	hasRWO := false
	for _, m := range modes {
		if m == "ReadWriteMany" || m == "ReadOnlyMany" {
			return false
		}
		if m == "ReadWriteOnce" || m == "ReadWriteOncePod" {
			hasRWO = true
		}
	}
	return hasRWO
}
