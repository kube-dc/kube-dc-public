import React from 'react';

import ControllerIcon from '../../../../docs/diagrams/icons/controller.svg';
import DataIcon from '../../../../docs/diagrams/icons/data-service.svg';
import LayersIcon from '../../../../docs/diagrams/icons/layers.svg';
import StorageIcon from '../../../../docs/diagrams/icons/storage.svg';
import VirtualMachineIcon from '../../../../docs/diagrams/icons/virtual-machine.svg';
import {LinearFlowDiagram} from './FlowDiagram';
import {
  DiagramBoundary,
  DiagramCallout,
  DiagramEdge,
  DiagramNode,
  DiagramSectionLabel,
  ExplainerDiagram,
} from './index';

export function ManagedSshImageOverviewDiagram(): React.JSX.Element {
  return (
    <ExplainerDiagram
      caption="The site job builds and tests each disk, stores it in the image bucket, imports it as a candidate with a retained snapshot, and selects it. The manager turns the selection into a mirror in every eligible Project, and each new VM's root disk is a copy-on-write clone of that snapshot."
      description="Inputs, the pinned vendor image and the guest package of the Kube-DC release, go into the vm-ssh-site-images job. The job bakes and tests the disk and uploads it as a qcow2 file to the cdi-os-images bucket. CDI imports the file from the bucket into a candidate in the vm-ssh-image-candidates namespace: a Block PVC with a retained VolumeSnapshot. The job then selects the candidate in the vm-ssh-managed-images ConfigMap. The manager reads the selection and creates a mirror VolumeSnapshot in each eligible Project. The mirror points at the same Ceph snapshot as the candidate. A new VM's root disk is a clone of the mirror, and the VM enrolls for managed SSH."
      diagramId="managed-ssh-image-overview"
      minWidth={900}
      title="How a managed SSH image reaches a VM"
      viewBox="0 0 900 600"
    >
      <DiagramEdge d="M250 101 H340" />
      <DiagramEdge d="M560 101 H650" kind="data" label="upload" labelWidth={66} labelX={605} labelY={106} />
      <DiagramEdge d="M760 142 V230" kind="data" label="CDI import" labelWidth={96} labelX={760} labelY={191} />
      <DiagramEdge d="M450 142 V230" kind="control" label="select" labelWidth={62} labelX={450} labelY={191} />
      <DiagramEdge d="M340 271 H250" kind="control" label="read" labelWidth={52} labelX={295} labelY={276} />
      <DiagramEdge d="M110 312 V400" kind="control" label="create" labelWidth={64} labelX={110} labelY={361} />
      <DiagramEdge d="M760 312 C760 356 200 356 200 388 V400" kind="data" label="same Ceph snapshot" labelWidth={160} labelX={480} labelY={361} tone="data" />
      <DiagramEdge d="M250 441 H340" kind="data" />
      <DiagramEdge d="M560 441 H650" />
      <DiagramSectionLabel label="BUILD · STORE · SELECT · MIRROR · CLONE" lineTo={872} x={28} y={28} />
      <DiagramNode detail={['vendor image,', 'guest package']} height={82} icon={LayersIcon} title="Inputs" tone="source" width={220} x={30} y={60} />
      <DiagramNode detail={['vm-ssh-site-images', 'bake, test, publish']} height={82} title="Site job" tone="accent" width={220} x={340} y={60} />
      <DiagramNode detail={['cdi-os-images', 'one qcow2 a build']} height={82} icon={DataIcon} title="Image bucket" tone="storage" width={220} x={650} y={60} />
      <DiagramNode detail={['Project catalogs', 'and mirrors']} height={82} icon={ControllerIcon} title="Manager" width={220} x={30} y={230} />
      <DiagramNode detail={['vm-ssh-managed-', 'images ConfigMap']} height={82} title="Selection" width={220} x={340} y={230} />
      <DiagramNode detail={['Block PVC +', 'retained snapshot']} height={82} icon={StorageIcon} title="Candidate" tone="storage" width={220} x={650} y={230} />
      <DiagramNode detail={['VolumeSnapshot', 'in the Project']} height={82} title="Project mirror" width={220} x={30} y={400} />
      <DiagramNode detail={['copy-on-write', 'clone']} height={82} icon={StorageIcon} title="Root disk" tone="storage" width={220} x={340} y={400} />
      <DiagramNode detail={['enrolls, then', 'named logins']} height={82} icon={VirtualMachineIcon} title="Managed VM" width={220} x={650} y={400} />
      <DiagramCallout detail="Mirrors add no data, and each VM stores only the blocks it changes." height={64} title="One copy of each disk on Ceph, however many VMs use it" width={840} x={30} y={510} />
    </ExplainerDiagram>
  );
}

export function ManagedSshSiteJobDiagram(): React.JSX.Element {
  return (
    <LinearFlowDiagram
      caption="For each family, the job reuses the current image when its inputs are unchanged. Otherwise it bakes, tests, publishes and imports a new one. The new set is selected once its candidates are ready, and a family that fails at any step keeps its previous image in it."
      description="For each OS family, the vm-ssh-site-images job first computes an input key from the vendor image, the guest package, the baker and the publishing target. When the key matches the selected or pending entry and its disk is still in the bucket, it reuses that entry. Otherwise it bakes the vendor image with the guest package, boots two clones under KVM and runs a managed login test, uploads the disk to the bucket and, when configured, pushes a ContainerDisk copy to the registry depot, imports the disk as a Block DataVolume with a retained VolumeSnapshot, and finally writes the new record into the selection ConfigMap, keeping the old one as previous.json."
      diagramId="managed-ssh-site-job"
      sectionLabel="ONE FAMILY IN ONE DAILY RUN"
      steps={[
        {title: 'Check', detail: ['input key', 'same: reuse'], tone: 'source'},
        {title: 'Bake', detail: ['vendor disk', '+ agent']},
        {title: 'Test', detail: ['two clones', 'login test']},
        {title: 'Publish', detail: ['bucket', 'registry'], tone: 'storage'},
        {title: 'Import', detail: ['Block PVC', 'snapshot'], tone: 'storage'},
        {title: 'Select', detail: ['ConfigMap', 'record'], tone: 'accent'},
      ]}
      relationships={[{}, {}, {kind: 'data'}, {kind: 'data'}, {kind: 'control'}]}
      title="What the site job does for each family"
    />
  );
}

export function ManagedSshProjectMirrorDiagram(): React.JSX.Element {
  return (
    <ExplainerDiagram
      caption="The candidate and its snapshot stay in vm-ssh-image-candidates. The manager adds a cluster-scoped mirror content with the same snapshot handle and binds a mirror VolumeSnapshot to it in the Project. A VM's root disk restores from that mirror, so Ceph clones the original snapshot directly."
      description="In the vm-ssh-image-candidates namespace, the candidate disk is a Block PVC on the rbd-vm class that CDI imported, and the candidate snapshot is a retained VolumeSnapshot of it on the rbd-vm-golden class. The manager creates a cluster-scoped VolumeSnapshotContent named kdc-vm-ssh-mirror-something, pre-provisioned with the candidate's snapshot handle and the Retain deletion policy. In the Project namespace it binds a VolumeSnapshot named kdc-vm-ssh-source-something to that content and lists it in the Project image catalog. When a user creates a managed SSH VM, its root disk claim, kdc-vm-ssh-root followed by the VM UID, uses the mirror snapshot as its data source. Ceph creates a copy-on-write clone, and the VM boots from it."
      diagramId="managed-ssh-project-mirror"
      minWidth={900}
      title="How a candidate snapshot becomes a VM root disk in a Project"
      viewBox="0 0 900 520"
    >
      <DiagramEdge d="M280 136 H320" kind="data" />
      <DiagramEdge d="M560 136 H630" kind="data" label="handle" labelWidth={64} labelX={595} labelY={116} />
      <DiagramEdge d="M755 177 V295" kind="data" label="bound" labelWidth={60} labelX={755} labelY={243} />
      <DiagramEdge d="M630 336 H565" kind="data" label="restore" labelWidth={66} labelX={597} labelY={316} />
      <DiagramEdge d="M335 336 H270" label="boot" labelWidth={52} labelX={302} labelY={316} />
      <DiagramBoundary height={150} label="namespace vm-ssh-image-candidates" labelWidth={300} width={560} x={20} y={50} />
      <DiagramBoundary height={150} label="Project namespace" labelWidth={170} width={860} x={20} y={250} />
      <DiagramNode detail={['Block PVC, rbd-vm', 'imported by CDI']} height={82} icon={StorageIcon} title="Candidate disk" tone="storage" width={240} x={40} y={95} />
      <DiagramNode detail={['retained', 'rbd-vm-golden']} height={82} title="Candidate snapshot" tone="storage" width={240} x={320} y={95} />
      <DiagramNode detail={['cluster-scoped', 'same handle, Retain']} height={82} title="Mirror content" width={250} x={630} y={95} />
      <DiagramNode detail={['kdc-vm-ssh-source-*', 'in the catalog']} height={82} title="Mirror snapshot" tone="accent" width={230} x={630} y={295} />
      <DiagramNode detail={['kdc-vm-ssh-root-*', 'clone of snapshot']} height={82} title="Root disk" tone="storage" width={230} x={335} y={295} />
      <DiagramNode detail={['enrolls with', 'the backend']} height={82} icon={VirtualMachineIcon} title="Managed VM" width={230} x={40} y={295} />
      <DiagramCallout detail="Deleting a candidate or a mirror never affects a VM that is running." height={64} title="Ceph keeps a snapshot's blocks while any clone of it exists" width={860} x={20} y={430} />
    </ExplainerDiagram>
  );
}

export function ManagedSshGenerationLifecycleDiagram(): React.JSX.Element {
  return (
    <LinearFlowDiagram
      caption="A generation is built and imported as pending, becomes the selected image, stays as the rollback record and in Project catalogs after the next build, and is collected only after nothing has named it for the grace period."
      description="A generation starts as pending: built, published and imported, but not yet selected. It then becomes selected, and new VMs clone it. When a newer generation is selected, it is kept as the rollback record in previous.json, and Project catalogs keep its entry as Retained for 30 days. Once no record, catalog, mirror, snapshot content or hold names it, it is unused, and a 7-day grace period starts. After the grace period the manager deletes the candidate, and a later site job run removes its directory in the bucket."
      diagramId="managed-ssh-generation-lifecycle"
      sectionLabel="THE LIFE OF ONE GENERATION"
      steps={[
        {title: 'Pending', detail: ['built, imported', 'not selected'], tone: 'source'},
        {title: 'Selected', detail: ['new VMs', 'clone it'], tone: 'accent'},
        {title: 'Superseded', detail: ['rollback record', 'catalog 30 days']},
        {title: 'Unused', detail: ['nothing names it', '7-day grace'], tone: 'muted'},
        {title: 'Collected', detail: ['candidate, then', 'bucket copy'], tone: 'muted'},
      ]}
      relationships={[{kind: 'control'}, {kind: 'control'}, {kind: 'control'}, {kind: 'control'}]}
      title="The life of a managed SSH image generation"
    />
  );
}
