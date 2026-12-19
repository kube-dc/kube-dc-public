package clusterinit

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"time"

	"github.com/shalb/kube-dc/cli/internal/bootstrap/config"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/tools/clientcmd"
)

const preparedOptIn = "storage.kube-dc.com/prepared-images"
const preparedSnapshot = "storage.kube-dc.com/snapshot-class"

var preparedClasses = schema.GroupVersionResource{Group: "storage.k8s.io", Version: "v1", Resource: "storageclasses"}
var preparedSnapshotClasses = schema.GroupVersionResource{Group: "snapshot.storage.k8s.io", Version: "v1", Resource: "volumesnapshotclasses"}
var preparedProfiles = schema.GroupVersionResource{Group: "cdi.kubevirt.io", Version: "v1beta1", Resource: "storageprofiles"}
var preparedNamespaces = schema.GroupVersionResource{Version: "v1", Resource: "namespaces"}

func loadClassMove(fleet, target, previousFile string) (preparedVMStorage, preparedVMStorage, error) {
	var zero preparedVMStorage
	if err := ValidateClusterNameField(target); err != nil {
		return zero, zero, err
	}
	if err := refuseManagedLinks(fleet, target); err != nil {
		return zero, zero, err
	}
	load := func(path string) (preparedVMStorage, error) {
		env, err := config.LoadEnv(path)
		if err != nil {
			return zero, err
		}
		return preparedVMStorageFrom(env.AsMap())
	}
	previous, err := load(previousFile)
	if err != nil {
		return zero, zero, fmt.Errorf("read previous placement: %w", err)
	}
	profile, err := load(filepath.Join(fleet, "clusters", target, "cluster-config.env"))
	if err != nil {
		return zero, zero, fmt.Errorf("read target placement: %w", err)
	}
	if profile.class == previous.class {
		return zero, zero, fmt.Errorf("move requires a different StorageClass, snapshot-class-only changes are unsupported")
	}
	return previous, profile, nil
}

// SwitchPreparedClass moves only the seeder opt-in. It never writes a VM,
// snapshot, provider definition or release. The kubeconfig must be explicit.
func SwitchPreparedClass(ctx context.Context, fleet, target, previousFile, kubeconfig, clusterUID, resume string, apply bool, out io.Writer) error {
	previous, profile, err := loadClassMove(fleet, target, previousFile)
	if err != nil {
		return err
	}
	if kubeconfig == "" || clusterUID == "" {
		return fmt.Errorf("provide the target kubeconfig and expected kube-system UID")
	}
	cfg, err := clientcmd.BuildConfigFromFlags("", kubeconfig)
	if err != nil {
		return err
	}
	if cfg.Insecure || !strings.HasPrefix(cfg.Host, "https://") {
		return fmt.Errorf("the target must use verified TLS")
	}
	cfg.Timeout = 20 * time.Second
	client, err := dynamic.NewForConfig(cfg)
	if err != nil {
		return err
	}
	return switchPrepared(ctx, client, clusterUID, previous, profile, resume, apply, out)
}

func verifyMoveTarget(ctx context.Context, client dynamic.Interface, profile preparedVMStorage, class *unstructured.Unstructured) error {
	if fleetResourceString(*class, "provisioner") != profile.driver || fleetResourceString(*class, "volumeBindingMode") != "Immediate" || fleetResourceString(*class, "reclaimPolicy") != "Delete" {
		return fmt.Errorf("target %s needs the configured driver, Immediate binding and Delete reclaim", profile.class)
	}
	if profile.external {
		hasBlock := false
		for _, capability := range strings.Split(class.GetAnnotations()["storage.kube-dc.com/capabilities"], ",") {
			if strings.TrimSpace(capability) == "rwx-block" {
				hasBlock = true
			}
		}
		if !hasBlock || class.GetLabels()["storage.kube-dc.com/tier"] == "" || class.GetAnnotations()[preparedSnapshot] != profile.snapshot {
			return fmt.Errorf("target %s needs tier, rwx-block and snapshot-class metadata", profile.class)
		}
	}
	vsc, err := client.Resource(preparedSnapshotClasses).Get(ctx, profile.snapshot, metav1.GetOptions{})
	if err != nil {
		return err
	}
	if vsc.GetDeletionTimestamp() != nil || fleetResourceString(*vsc, "driver") != profile.driver || fleetResourceString(*vsc, "deletionPolicy") != "Retain" {
		return fmt.Errorf("%s must be a live Retain snapshot class for %s", profile.snapshot, profile.driver)
	}
	sp, err := client.Resource(preparedProfiles).Get(ctx, profile.class, metav1.GetOptions{})
	if err != nil {
		return err
	}
	sets, _, err := unstructured.NestedSlice(sp.Object, "status", "claimPropertySets")
	if err != nil {
		return err
	}
	for _, set := range sets {
		item, ok := set.(map[string]any)
		if !ok || item["volumeMode"] != "Block" || sp.GetDeletionTimestamp() != nil {
			continue
		}
		modes, _, err := unstructured.NestedStringSlice(item, "accessModes")
		if err != nil {
			return err
		}
		for _, mode := range modes {
			if mode == "ReadWriteMany" {
				return nil
			}
		}
	}
	return fmt.Errorf("%s CDI StorageProfile does not advertise Block with ReadWriteMany", profile.class)
}

func switchPrepared(ctx context.Context, client dynamic.Interface, clusterUID string, from, to preparedVMStorage, resume string, apply bool, out io.Writer) error {
	ns, err := client.Resource(preparedNamespaces).Get(ctx, "kube-system", metav1.GetOptions{})
	if err != nil {
		return err
	}
	if clusterUID == "" || string(ns.GetUID()) != clusterUID {
		return fmt.Errorf("cluster identity mismatch")
	}
	classes := client.Resource(preparedClasses)
	list, err := classes.List(ctx, metav1.ListOptions{})
	if err != nil {
		return err
	}
	if list.GetContinue() != "" {
		return fmt.Errorf("incomplete StorageClass inventory")
	}
	byName := map[string]*unstructured.Unstructured{}
	active := ""
	for i := range list.Items {
		sc := &list.Items[i]
		byName[sc.GetName()] = sc
		if sc.GetAnnotations()[preparedOptIn] == "true" {
			if active != "" {
				return fmt.Errorf("multiple classes already select prepared images")
			}
			active = sc.GetName()
		}
	}
	src, dst := byName[from.class], byName[to.class]
	for _, sc := range []*unstructured.Unstructured{src, dst} {
		if sc == nil || sc.GetDeletionTimestamp() != nil || sc.GetUID() == "" || sc.GetResourceVersion() == "" {
			return fmt.Errorf("both StorageClasses must exist with live identities")
		}
	}
	if from.class == to.class || fleetResourceString(*src, "provisioner") != from.driver || (from.external && src.GetAnnotations()[preparedSnapshot] != from.snapshot) {
		return fmt.Errorf("old class differs from the saved profile")
	}
	if err := verifyMoveTarget(ctx, client, to, dst); err != nil {
		return err
	}
	// After an ambiguous removal or add, a normal retry must not mistake
	// an empty inventory for authorization to use an external class. Only
	// complete the original move, with both previewed identities intact.
	pair := string(src.GetUID()) + "," + string(dst.GetUID())
	if resume != "" && (!from.external || !to.external || resume != pair || active != "") {
		return fmt.Errorf("resume requires the original external class UIDs and no prepared opt-in")
	}
	if (active == to.class && to.external) || (active == "" && !to.external) {
		fmt.Fprintf(out, "The prepared class is already %s.\n", to.class)
		return nil
	}
	if resume == "" && active != from.class && !(active == "" && !from.external) {
		return fmt.Errorf("observed opt-in %q differs from the saved source %s", active, from.class)
	}
	// Each merge patch is guarded by the identity and version we inspected.
	// A default profile uses the implicit class and needs no annotation.
	patch := func(ctx context.Context, sc *unstructured.Unstructured, value any, preview bool) (*unstructured.Unstructured, error) {
		body, err := json.Marshal(map[string]any{"metadata": map[string]any{"uid": sc.GetUID(), "resourceVersion": sc.GetResourceVersion(), "annotations": map[string]any{preparedOptIn: value}}})
		if err != nil {
			return nil, err
		}
		opts := metav1.PatchOptions{}
		if preview {
			opts.DryRun = []string{metav1.DryRunAll}
		}
		updated, err := classes.Patch(ctx, sc.GetName(), types.MergePatchType, body, opts)
		if err != nil {
			return nil, err
		}
		if updated.GetUID() != sc.GetUID() || (updated.GetAnnotations()[preparedOptIn] == "true") != (value != nil) {
			return nil, fmt.Errorf("unexpected annotation after patch on %s", sc.GetName())
		}
		return updated, nil
	}
	if active != "" {
		if _, err := patch(ctx, src, nil, true); err != nil {
			return err
		}
	}
	if to.external {
		if _, err := patch(ctx, dst, "true", true); err != nil {
			return err
		}
	}
	fmt.Fprintf(out, "Verified %s -> %s for cluster %s.\n", from.class, to.class, clusterUID)
	if from.external && to.external {
		fmt.Fprintf(out, "Source and target UIDs for recovery: %s.\n", pair)
	}
	if !apply {
		fmt.Fprintln(out, "Preview only. No persisted change.")
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	// Once the first persisted write starts, finish the guarded sequence even
	// when the caller disconnects. Every request still has a bounded timeout.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 90*time.Second)
	defer cancel()
	var removed *unstructured.Unstructured
	if active != "" {
		removed, err = patch(ctx, src, nil, false)
		if err != nil {
			return fmt.Errorf("source update failed, check the opt-in before retrying: %w", err)
		}
	}
	if to.external {
		if _, err = patch(ctx, dst, "true", false); err != nil {
			// A transport failure may hide a successful write. Never reassert
			// the old opt-in in that case, or over a concurrent class change.
			if removed != nil && (apierrors.IsConflict(err) || apierrors.IsForbidden(err) || apierrors.IsInvalid(err)) {
				current, readErr := classes.List(ctx, metav1.ListOptions{})
				if readErr == nil && current.GetContinue() == "" {
					empty := true
					for i := range current.Items {
						if current.Items[i].GetAnnotations()[preparedOptIn] == "true" {
							empty = false
						}
					}
					if empty {
						if _, restoreErr := patch(ctx, removed, "true", false); restoreErr == nil {
							return fmt.Errorf("target refused, source restored: %w", err)
						}
					}
				}
			}
			return fmt.Errorf("target update failed, inspect both classes before resuming reconciliation: %w", err)
		}
	}
	current, err := classes.List(ctx, metav1.ListOptions{})
	if err != nil {
		return fmt.Errorf("cannot verify the prepared class switch: %w", err)
	}
	if current.GetContinue() != "" {
		return fmt.Errorf("cannot verify a partial StorageClass inventory")
	}
	verified := false
	for i := range current.Items {
		sc := &current.Items[i]
		selected := sc.GetAnnotations()[preparedOptIn] == "true"
		if selected != (sc.GetName() == to.class && to.external) {
			return fmt.Errorf("concurrent change to prepared opt-in on %s, keep seeding paused", sc.GetName())
		}
		if sc.GetName() == to.class && sc.GetUID() == dst.GetUID() && sc.GetDeletionTimestamp() == nil {
			verified = true
		}
	}
	if !verified {
		return fmt.Errorf("target class missing or replaced during switch")
	}
	fmt.Fprintf(out, "Prepared image class switched to %s. Check every Project seed.\n", to.class)
	return nil
}
