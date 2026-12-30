import {BlockStorage, Bucket, VirtualMachine} from '../Workspace/product';
import {ArchiveRestore, Boxes, Clock3, Layers, ListChecks, Network, Package, Search, Settings2} from 'lucide-react';
import React from 'react';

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
      viewBox="0 0 900 672"
    >
      <DiagramEdge d="M250 113 H340" />
      <DiagramEdge d="M560 113 H650" kind="data" label="upload" labelWidth={66} labelX={605} labelY={97} />
      <DiagramEdge d="M760 166 V254" kind="data" label="CDI import" labelWidth={96} labelX={824} labelY={215} />
      <DiagramEdge d="M450 166 V254" kind="control" label="select" labelWidth={62} labelX={500} labelY={215} />
      <DiagramEdge d="M340 307 H250" kind="control" label="read" labelWidth={52} labelX={295} labelY={291} />
      <DiagramEdge d="M110 360 V448" kind="control" label="create" labelWidth={64} labelX={165} labelY={409} />
      <DiagramEdge points={[[760, 360], [760, 404], [200, 404], [200, 448]]} kind="data" label="same Ceph snapshot" labelWidth={160} labelX={480} labelY={387} tone="data" />
      <DiagramEdge d="M250 501 H340" kind="data" />
      <DiagramEdge d="M560 501 H650" />
      <DiagramSectionLabel label="BUILD · STORE · SELECT · MIRROR · CLONE" lineTo={872} x={28} y={28} />
      <DiagramNode tile detail={['vendor image,', 'guest package']} height={106} icon={Layers} title="Inputs" tone="source" width={220} x={30} y={60} />
      <DiagramNode tile icon={Clock3} detail={['vm-ssh-site-images', 'bake, test, publish']} height={106} title="Site job" tone="accent" width={220} x={340} y={60} />
      <DiagramNode tile detail={['cdi-os-images', 'one qcow2 a build']} height={106} icon={Bucket} title="Image bucket" tone="storage" width={220} x={650} y={60} />
      <DiagramNode tile detail={['Project catalogs', 'and mirrors']} height={106} icon={Settings2} title="Manager" width={220} x={30} y={254} />
      <DiagramNode tile icon={ListChecks} detail={['vm-ssh-managed-', 'images ConfigMap']} height={106} title="Selection" width={220} x={340} y={254} />
      <DiagramNode tile detail={['Block PVC +', 'retained snapshot']} height={106} icon={ListChecks} title="Candidate" tone="storage" width={220} x={650} y={254} />
      <DiagramNode tile icon={ArchiveRestore} detail={['VolumeSnapshot', 'in the Project']} height={106} title="Project mirror" width={220} x={30} y={448} />
      <DiagramNode tile detail={['copy-on-write', 'clone']} height={106} icon={BlockStorage} title="Root disk" tone="storage" width={220} x={340} y={448} />
      <DiagramNode tile detail={['enrolls, then', 'named logins']} height={106} icon={VirtualMachine} title="Managed VM" width={220} x={650} y={448} />
      <DiagramCallout detail="Mirrors add no data, and each VM stores only the blocks it changes." height={64} title="One copy of each disk on Ceph, however many VMs use it" width={840} x={30} y={582} />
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
        {title: 'Check', detail: ['input key', 'same: reuse'], tone: 'source', icon: Search},
        {title: 'Bake', detail: ['vendor disk', '+ agent'], icon: Package},
        {title: 'Test', detail: ['two clones', 'login test'], icon: Search},
        {title: 'Publish', detail: ['bucket', 'registry'], tone: 'storage', icon: Boxes},
        {title: 'Import', detail: ['Block PVC', 'snapshot'], tone: 'storage', icon: Network},
        {title: 'Select', detail: ['ConfigMap', 'record'], tone: 'accent', icon: ListChecks},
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
      viewBox="0 0 940 544"
    >
      <DiagramEdge d="M280 136 H320" kind="data" />
      <DiagramEdge d="M560 136 H670" kind="data" label="handle" labelWidth={64} labelX={625} labelY={116} />
      <DiagramEdge d="M785 177 V295" kind="data" label="bound" labelWidth={60} labelX={834} labelY={229} />
      <DiagramEdge d="M670 348 H565" kind="data" label="restore" labelWidth={66} labelX={617} labelY={316} />
      <DiagramEdge d="M335 348 H270" label="boot" labelWidth={52} labelX={302} labelY={316} />
      <DiagramBoundary height={150} label="namespace vm-ssh-image-candidates" labelWidth={300} width={560} x={20} y={50} />
      <DiagramBoundary height={174} label="Project namespace" labelWidth={170} width={900} x={20} y={250} />
      <DiagramNode detail={['Block PVC, rbd-vm', 'imported by CDI']} height={82} icon={BlockStorage} title="Candidate disk" tone="storage" width={240} x={40} y={95} />
      <DiagramNode icon={ArchiveRestore} detail={['retained', 'rbd-vm-golden']} height={82} title="Candidate snapshot" tone="storage" width={240} x={320} y={95} />
      <DiagramNode icon={ArchiveRestore} detail={['cluster-scoped', 'same handle, Retain']} height={82} title="Mirror content" width={250} x={670} y={95} />
      <DiagramNode tile icon={ArchiveRestore} detail={['kdc-vm-ssh-source-*', 'in the catalog']} height={106} title="Mirror snapshot" tone="accent" width={230} x={670} y={295} />
      <DiagramNode tile icon={BlockStorage} detail={['kdc-vm-ssh-root-*', 'clone of snapshot']} height={106} title="Root disk" tone="storage" width={230} x={335} y={295} />
      <DiagramNode tile detail={['enrolls with', 'the backend']} height={106} icon={VirtualMachine} title="Managed VM" width={230} x={40} y={295} />
      <DiagramCallout detail="Deleting a candidate or a mirror never affects a VM that is running." height={64} title="Ceph keeps a snapshot's blocks while any clone of it exists" width={900} x={20} y={454} />
    </ExplainerDiagram>
  );
}

export function ManagedSshGenerationLifecycleDiagram(): React.JSX.Element {
  return (
    <LinearFlowDiagram
      caption="A generation is built and imported as pending, becomes the selected image, stays as the rollback record and in Project catalogs after the next build, and is collected only after nothing has named it for the grace period."
      description="A generation starts as pending: built, published and imported, but not yet selected. It then becomes selected, and new VMs clone it. When a newer generation is selected, it is kept as the rollback record in previous.json, and Project catalogs keep its entry as Retained for the retention time, 30 days by default. Once no record, catalog, mirror, snapshot content or hold names it, it is unused, and a 7-day grace period starts. After the grace period the manager deletes the candidate, and a later site job run removes its directory in the bucket."
      diagramId="managed-ssh-generation-lifecycle"
      sectionLabel="THE LIFE OF ONE GENERATION"
      steps={[
        {title: 'Pending', detail: ['built, imported', 'not selected'], tone: 'source', icon: Boxes},
        {title: 'Selected', detail: ['new VMs', 'clone it'], tone: 'accent', icon: ListChecks},
        {title: 'Superseded', detail: ['rollback record', 'catalog retention'], icon: Boxes},
        {title: 'Unused', detail: ['nothing names it', '7-day grace'], tone: 'muted', icon: Boxes},
        {title: 'Collected', detail: ['candidate, then', 'bucket copy'], tone: 'muted', icon: Boxes},
      ]}
      relationships={[{kind: 'control'}, {kind: 'control'}, {kind: 'control'}, {kind: 'control'}]}
      title="The life of a managed SSH image generation"
    />
  );
}
