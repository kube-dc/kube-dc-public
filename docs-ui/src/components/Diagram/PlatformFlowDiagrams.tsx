import {BlockStorage, Bucket} from '../Workspace/product';
import {Boxes, ChartNoAxesCombined, GitBranch, Network, RefreshCw, Search, Server, Settings2, Terminal} from 'lucide-react';
import {DiagramBoundary, DiagramEdge, DiagramNode, DiagramSectionLabel, ExplainerDiagram} from './index';
import {LinearFlowDiagram} from './FlowDiagram';

export function RookObjectStorageFlowDiagram(): React.JSX.Element {
  return (
    <ExplainerDiagram
      caption="Flux applies the storage layout from Fleet. Rook provisions both system and Project buckets. Publishing an HTTPS endpoint is a separate choice."
      description="The installer writes the selected storage mode to Fleet. Flux reconciles Rook Ceph. The ceph-bucket StorageClass provisions ObjectBucketClaims for Mimir and Loki and for Project workloads. A workload receives a Secret with credentials and a ConfigMap with connection details."
      diagramId="rook-object-storage-flow-explainer"
      title="From installation to a Project bucket"
      minWidth={840}
      viewBox="0 0 900 512"
    >
      <DiagramSectionLabel label="PLATFORM INSTALLATION" x={28} y={28} lineTo={872} />
      <DiagramEdge d="M266 109 H330" kind="control" />
      <DiagramEdge d="M570 109 H634" kind="control" />
      <DiagramNode x={26} y={66} width={240} height={86} icon={Terminal} title="bootstrap init" detail="Storage layout" tone="source" />
      <DiagramNode x={330} y={66} width={240} height={86} icon={GitBranch} title="Fleet" detail="Cluster overlay" />
      <DiagramNode x={634} y={66} width={240} height={86} icon={RefreshCw} title="Flux" detail="Reconciliation" />

      <DiagramBoundary x={26} y={188} width={848} height={302} label="ROOK CEPH" labelWidth={116} />
      <DiagramEdge points={[[754, 152], [754, 232], [450, 232], [450, 254]]} kind="control" />
      <DiagramNode x={298} y={254} width={304} height={76} icon={BlockStorage} title="Object store" detail="RGW · ceph-bucket class" tone="accent" />
      <DiagramEdge points={[[450, 330], [450, 360], [246, 360], [246, 390]]} />
      <DiagramEdge points={[[450, 330], [450, 360], [654, 360], [654, 390]]} />
      <DiagramNode x={76} y={390} width={340} height={76} icon={ChartNoAxesCombined} title="System buckets" detail="Mimir metrics · Loki logs" />
      <DiagramNode x={484} y={390} width={340} height={76} icon={Bucket} title="Project buckets" detail="Secret and ConfigMap per claim" tone="storage" />
    </ExplainerDiagram>
  );
}

export function Metal3RemediationDiagram(): React.JSX.Element {
  return (
    <LinearFlowDiagram
      caption="Remediation is a bounded recovery attempt: health detection creates a Metal3 request, CAPM3 power-cycles and isolates the host, and operators inspect terminal failure before any reviewed reprovision or replacement."
      description="MachineHealthCheck detects a worker whose Ready condition remains Unknown for five minutes and creates a Metal3Remediation request. The CAPM3 remediation controller powers the server off through its BMC, applies the out-of-service taint, then powers it on. The RKE2 agent reconnects and the Node becomes Ready. If retryLimit is exhausted, remediation reports failure and requires operator review rather than assuming automatic replacement."
      diagramId="metal3-remediation-explainer"
      sectionLabel="BARE-METAL HEALTH RECOVERY"
      steps={[
        {title: 'Health check', detail: ['Ready = ?', '5 minutes'], icon: Search},
        {title: 'Remediation CR', detail: 'Metal3 request', tone: 'source', icon: Boxes},
        {title: 'CAPM3', detail: ['off + taint', 'power on'], icon: Settings2, tone: 'accent'},
        {title: 'Worker reboot', detail: ['RKE2', 'reconnects'], icon: Server},
        {title: 'Outcome', detail: ['Ready / failed', 'retryLimit'], icon: Boxes},
      ]}
      relationships={[{kind: 'control'}, {kind: 'control'}, {kind: 'control'}, {}]}
      title="Metal3 worker remediation sequence"
    />
  );
}

export function TenantVlanLifecycleDiagram(): React.JSX.Element {
  return (
    <LinearFlowDiagram
      caption="The platform owns the physical wire and Organization allocation; only the final reversible ProjectNetwork attachment is delegated to the Organization administrator."
      description="A platform administrator defines one FabricSegment for a physical ProviderNetwork and VLAN ID. A platform administrator creates a FabricSegmentAllocation that delegates that segment to Organization acme. An Organization administrator then creates, removes, or rebinds a ProjectNetwork attachment for Project production."
      diagramId="tenant-vlan-lifecycle-explainer"
      sectionLabel="WIRE · ALLOCATION · PROJECT ATTACHMENT"
      steps={[
        {title: 'FabricSegment', detail: ['physical wire', 'pn-ext-4014'], icon: Network},
        {title: 'Allocation', detail: ['Organization acme', 'platform owned'], icon: Settings2, tone: 'accent'},
        {title: 'ProjectNetwork', detail: ['production', 'Org reversible'], icon: Network},
      ]}
      relationships={[{label: 'delegate', labelWidth: 72, kind: 'control'}, {label: 'assign', labelWidth: 62, kind: 'control'}]}
      title="Tenant attachment to a physical VLAN"
    />
  );
}
