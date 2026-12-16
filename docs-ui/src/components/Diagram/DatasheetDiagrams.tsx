import {BlockStorage, Bucket, ManagedCluster, ServiceGrid, VirtualMachine} from '../Workspace/product';
import {AppWindow, ArchiveRestore, Building2, ChartNoAxesCombined, CircleCheck, Container, CreditCard, FileText, ListChecks, Network, Server, Settings2, Users} from 'lucide-react';
import {
  DiagramBoundary,
  DiagramCallout,
  DiagramEdge,
  DiagramNode,
  DiagramSectionLabel,
  ExplainerDiagram,
} from './index';
import {LinearFlowDiagram} from './FlowDiagram';

export function ManagedKubernetesSizingDiagram(): React.JSX.Element {
  return (
    <ExplainerDiagram
      caption="Usage metrics feed bounded recommendations to the control plane and datastore; the platform applies them in place where possible and preserves etcd quorum."
      description="Usage metrics feed a VerticalPodAutoscaler constrained by configured resource floors and ceilings. It recommends in-place resizing for hosted control-plane Pods where possible and quorum-aware resizing for etcd members."
      diagramId="datasheet-managed-kubernetes-sizing"
      minWidth={820}
      title="Managed Kubernetes control-plane right-sizing"
      viewBox="0 0 820 330"
    >
      <DiagramEdge d="M220 157 H270" kind="data" />
      <DiagramEdge points={[[550, 137], [560, 137], [560, 98], [570, 98]]} kind="control" />
      <DiagramEdge points={[[550, 177], [560, 177], [560, 238], [570, 238]]} kind="control" />
      <DiagramSectionLabel label="BOUNDED AUTOMATIC RIGHT-SIZING" lineTo={792} x={28} y={28} />
      <DiagramNode detail="observed load" height={82} icon={ChartNoAxesCombined} title="Usage metrics" tone="source" width={190} x={30} y={116} />
      <DiagramNode detail={['configured floors', 'targets · ceilings']} height={102} icon={Settings2} title="Vertical autoscaler" tone="accent" width={280} x={270} y={106} />
      <DiagramNode detail="in-place resize" height={82} icon={Container} title="Control-plane Pods" width={230} x={570} y={57} />
      <DiagramNode detail="quorum-aware" height={82} icon={Users} title="etcd members" tone="storage" width={230} x={570} y={197} />
    </ExplainerDiagram>
  );
}

export function ManagedKubernetesUpgradeDiagram(): React.JSX.Element {
  return (
    <LinearFlowDiagram
      caption="The tenant selects a supported target; the hosted control plane moves first, worker pools roll in bounded steps, and the tenant can validate between stages."
      description="A tenant selects a supported Kubernetes target version. Kube-DC upgrades the hosted control plane first, then rolls worker pools by joining replacement nodes, draining old nodes, and removing them. The tenant validates before continuing."
      diagramId="datasheet-managed-kubernetes-upgrade"
      sectionLabel="STAGED · TENANT-CONTROLLED UPGRADE"
      steps={[
        {title: 'Select version', detail: 'supported target', tone: 'source', icon: ListChecks},
        {title: 'Control plane', detail: 'upgrades first', icon: CreditCard, tone: 'accent'},
        {title: 'Worker pools', detail: ['join · drain', 'leave in steps'], icon: Server},
        {title: 'Validate', detail: 'pause or continue', icon: CircleCheck},
      ]}
      title="Managed Kubernetes upgrade sequence"
    />
  );
}

export function DataProtectionDiagram(): React.JSX.Element {
  return (
    <ExplainerDiagram
      caption="Each service protects its own data class: backup-enabled services and Managed Cluster etcd use Project S3, VM and volume snapshots stay in the storage pool, and an enterprise backup integration is required for copies outside the platform's storage failure domain."
      description="Managed services use family-specific backup and restore mechanisms where the plan enables them. Managed Cluster etcd writes scheduled snapshots to the same Project service and restores supported datastore topologies. Virtual machine and PersistentVolume snapshots remain in the platform storage pool. Git contains desired platform configuration, not workload backups. An operator-configured enterprise integration copies protected data off site when required."
      diagramId="datasheet-data-protection"
      minWidth={900}
      title="Service-owned data protection boundaries"
      viewBox="0 0 900 680"
    >
      <DiagramEdge bidirectional d="M280 166 H340" kind="data" />
      <DiagramEdge bidirectional d="M280 306 H340" kind="data" />
      <DiagramEdge d="M620 255 H650" kind="asynchronous" />
      <DiagramEdge d="M280 521 H340" kind="data" />
      <DiagramSectionLabel label="BACKUP SCOPE FOLLOWS THE DATA OWNER" lineTo={872} x={28} y={28} />
      <DiagramBoundary height={370} label="PROJECT S3 · SERVICE BACKUPS" labelWidth={260} width={300} x={320} y={70} />
      <DiagramNode detail="service owner" height={82} icon={ServiceGrid} title="Managed services" width={250} x={30} y={125} />
      <DiagramNode detail="service owner" height={82} icon={ManagedCluster} title="Managed Clusters" width={250} x={30} y={265} />
      <DiagramNode detail={['plan-defined backups', 'test recovery']} height={82} icon={Network} title="Service backups" tone="storage" width={250} x={340} y={125} />
      <DiagramNode detail={['scheduled snapshots', 'restore by topology']} height={82} icon={ArchiveRestore} title="etcd snapshots" tone="storage" width={250} x={340} y={265} />
      <DiagramNode detail={['off-site copy', 'separate domain']} height={102} icon={ArchiveRestore} title="Enterprise backup" tone="external" width={220} x={650} y={204} />
      <DiagramNode detail="point-in-time copies" height={82} icon={VirtualMachine} title="VMs + volumes" width={250} x={30} y={480} />
      <DiagramNode detail="snapshot storage" height={82} icon={BlockStorage} title="Storage pool" tone="storage" width={280} x={340} y={480} />
      <DiagramCallout detail="Desired state is not a backup of service or workload data." height={72} title="Git configuration" width={600} x={150} y={590} />
    </ExplainerDiagram>
  );
}

export function ObservabilityPipelineDiagram(): React.JSX.Element {
  return (
    <ExplainerDiagram
      caption="Organization reconciliation provisions Grafana, metrics tenancy and log routing; workloads and managed control planes feed the shared data layer, while tenant-scoped queries return only that organization's data."
      description="When an Organization is created, Kube-DC controllers provision its Grafana organization and dashboards, a Mimir metrics tenant, and Loki log routing. Project workloads and managed-cluster control planes send telemetry to the shared multi-tenant stack. Organization members authenticate with SSO and query only their tenant scope through Grafana."
      diagramId="datasheet-observability-pipeline"
      minWidth={900}
      title="Per-Organization observability provisioning and data flow"
      viewBox="0 0 900 570"
    >
      <DiagramEdge d="M220 112 H280" kind="control" />
      <DiagramEdge d="M620 112 H680" kind="control" />
      <DiagramEdge d="M230 322 H280" kind="data" />
      <DiagramEdge points={[[230, 442], [245, 442], [245, 362], [280, 362]]} kind="data" />
      <DiagramEdge d="M620 342 H680" kind="data" />
      <DiagramEdge d="M770 302 V153" />
      <DiagramSectionLabel label="PROVISION · COLLECT · ISOLATE · PRESENT" lineTo={872} x={28} y={28} />
      <DiagramNode icon={Building2} detail="tenant lifecycle" height={82} title="Organization" tone="source" width={190} x={30} y={71} />
      <DiagramNode detail="automatic reconciliation" height={82} icon={Settings2} title="Kube-DC controllers" tone="accent" width={340} x={280} y={71} />
      <DiagramNode detail={['Grafana org', 'dashboards']} height={82} icon={ChartNoAxesCombined} title="Tenant view" width={190} x={680} y={71} />
      <DiagramNode detail={['apps · VMs', 'databases']} height={82} icon={Container} title="Project workloads" width={210} x={20} y={281} />
      <DiagramNode detail={['API servers', 'controllers']} height={82} icon={CreditCard} title="Control planes" width={210} x={20} y={401} />
      <DiagramBoundary height={190} label="SHARED STACK · TENANT-SCOPED DATA" labelWidth={330} width={380} x={260} y={250} />
      <DiagramNode detail={['Mimir metrics', 'Loki logs']} height={92} icon={ChartNoAxesCombined} title="Telemetry store" tone="storage" width={340} x={280} y={302} />
      <DiagramNode icon={Users} detail="organization SSO" height={82} title="Tenant members" width={190} x={680} y={302} />
      <DiagramCallout detail="Retention and coverage remain operator-defined." height={64} title="Deployment policy" width={560} x={170} y={490} />
    </ExplainerDiagram>
  );
}

export function GpuServiceModelDiagram(): React.JSX.Element {
  return (
    <ExplainerDiagram
      caption="The accelerator catalog offers a density-oriented shared slice for containers and a whole-device VM path; model-specific quota bounds use, while a separate Organization reservation holds healthy capacity."
      description="A published accelerator catalog exposes two governed products. Shared GPU assigns a fixed memory slice to container workloads with cooperative compute sharing. Dedicated GPU attaches one whole device to a virtual machine that is not live-migratable. Per-model entitlement limits concurrent use, while an optional Organization reservation holds healthy capacity separately."
      diagramId="datasheet-gpu-service-model"
      minWidth={900}
      title="Governed shared and dedicated GPU services"
      viewBox="0 0 900 530"
    >
      <DiagramEdge points={[[450, 150], [450, 184], [230, 184], [230, 222]]} />
      <DiagramEdge points={[[450, 150], [450, 184], [670, 184], [670, 222]]} />
      <DiagramEdge d="M230 304 V356" />
      <DiagramEdge d="M670 304 V356" />
      <DiagramEdge points={[[170, 456], [50, 456], [50, 109], [290, 109]]} kind="control" />
      <DiagramEdge points={[[730, 456], [850, 456], [850, 109], [610, 109]]} kind="control" />
      <DiagramSectionLabel label="CATALOG · ENTITLEMENT · CAPACITY" lineTo={872} x={28} y={28} />
      <DiagramNode detail="qualified products" height={82} icon={FileText} title="Accelerator catalog" tone="accent" width={320} x={290} y={68} />
      <DiagramNode detail="fixed memory slice" height={82} icon={VirtualMachine} title="Shared GPU" width={300} x={80} y={222} />
      <DiagramNode detail="whole device" height={82} icon={VirtualMachine} title="Dedicated GPU VM" width={300} x={520} y={222} />
      <DiagramNode detail={['container workloads', 'cooperative compute']} height={82} icon={AppWindow} title="Density path" width={300} x={80} y={356} />
      <DiagramNode detail={['stronger guest boundary', 'not live-migratable']} height={82} icon={VirtualMachine} title="Isolation path" width={300} x={520} y={356} />
      <DiagramCallout detail="bounds concurrent use" height={64} title="Per-model entitlement" width={300} x={20} y={456} />
      <DiagramCallout detail="holds healthy devices" height={64} title="Organization reservation" width={300} x={580} y={456} />
    </ExplainerDiagram>
  );
}

export function StorageServiceDiagram(): React.JSX.Element {
  return (
    <ExplainerDiagram
      caption="Rook manages the platform object store. The volume classes you publish determine which disks, shared filesystems and snapshot operations tenants can use."
      description="Raw devices or block PVCs back the Rook Ceph object store. System and Project buckets use S3. Volume claims use storage classes for block or filesystem access. A compatible CSI driver and a corresponding snapshot class enable volume snapshots."
      diagramId="datasheet-storage-services"
      minWidth={850}
      title="Object storage and persistent volumes"
      viewBox="0 0 900 430"
    >
      <DiagramSectionLabel label="BUCKETS" lineTo={423} x={28} y={28} />
      <DiagramSectionLabel label="VOLUMES" lineTo={872} x={476} y={28} />
      <DiagramEdge d="M226 146 V187" kind="control" />
      <DiagramEdge d="M674 146 V187" kind="control" />
      <DiagramEdge d="M226 267 V308" kind="data" />
      <DiagramEdge d="M674 267 V308" kind="data" />
      <DiagramNode x={44} y={66} width={364} height={80} icon={Server} title="Rook Ceph" detail="Raw disks or block PVCs" />
      <DiagramNode x={492} y={66} width={364} height={80} icon={BlockStorage} title="Volume storage" detail="RBD, local disks or external CSI" />
      <DiagramNode x={44} y={187} width={364} height={80} icon={Bucket} title="ObjectBucketClaim" detail="ceph-bucket · S3 credentials" tone="accent" />
      <DiagramNode x={492} y={187} width={364} height={80} icon={BlockStorage} title="PersistentVolumeClaim" detail="StorageClass and access mode" tone="accent" />
      <DiagramNode x={44} y={308} width={364} height={90} icon={ArchiveRestore} title="S3 buckets" detail={['System data, application files', 'and backup archives']} tone="storage" />
      <DiagramNode x={492} y={308} width={364} height={90} icon={VirtualMachine} title="Workload volumes" detail={['Pod filesystems and VM disks', 'Snapshots on supported classes']} tone="storage" />
    </ExplainerDiagram>
  );
}
