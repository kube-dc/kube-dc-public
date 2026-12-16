import {ManagedCluster, ServiceGrid, VirtualMachine} from '../Workspace/product';
import {AppWindow, ChartNoAxesCombined, Cloud, Container, Fingerprint, GitBranch, Route, Settings2, ShieldCheck, Users, Webhook} from 'lucide-react';
import {
  DiagramBoundary,
  DiagramEdge,
  DiagramNode,
  DiagramSectionLabel,
  ExplainerDiagram,
} from './index';

export default function ArchitecturalLayersDiagram(): React.JSX.Element {
  return (
    <ExplainerDiagram
      caption="Kube-DC architectural layers. Organizations and Projects govern resources in the management cluster; Managed Clusters retain separate API, authorization, and CNI boundaries."
      description="Users access the console, admin console, and CLI, which call Kubernetes and backend APIs. Kube-DC controllers reconcile Organization and Project governance, platform integrations, networking, compute, data services, Project workloads, and Managed Clusters. These capabilities run on the Kubernetes management cluster and physical or cloud infrastructure. Fleet and Flux separately install and configure the management cluster."
      diagramId="architectural-layers-explainer"
      minWidth={840}
      title="Kube-DC architectural layers"
      viewBox="0 0 840 1002"
    >
      <DiagramEdge d="M210 91 H270" />
      <DiagramEdge d="M520 91 H580" />
      <DiagramEdge points={[[690, 132], [690, 160], [420, 160], [420, 185]]} kind="control" />

      <DiagramEdge points={[[330, 257], [330, 278], [125, 278], [125, 295]]} kind="asynchronous" />
      <DiagramEdge points={[[390, 257], [390, 278], [328, 278], [328, 295]]} kind="asynchronous" />
      <DiagramEdge points={[[450, 257], [450, 278], [513, 278], [513, 295]]} kind="asynchronous" />
      <DiagramEdge points={[[510, 257], [510, 278], [715, 278], [715, 295]]} kind="asynchronous" />

      <DiagramEdge allowDetachedEnd d="M420 257 V479" directed={false} kind="control" />
      <DiagramEdge d="M170 479 H670" directed={false} kind="control" />
      <DiagramEdge d="M170 479 V504" kind="control" />
      <DiagramEdge d="M420 479 V504" kind="control" />
      <DiagramEdge d="M670 479 V504" kind="control" />

      <DiagramEdge d="M170 610 V627" directed={false} />
      <DiagramEdge allowDetachedEnd d="M420 610 V627" directed={false} />
      <DiagramEdge d="M670 610 V627" directed={false} />
      <DiagramEdge d="M170 627 H670" directed={false} />
      <DiagramEdge allowDetachedStart d="M290 627 V652" />
      <DiagramEdge allowDetachedStart d="M600 627 V652" />

      <DiagramEdge d="M420 879 V902" />
      <DiagramEdge d="M210 843 H270" kind="asynchronous" />

      <DiagramSectionLabel label="ACCESS AND MANAGEMENT" lineTo={812} x={28} y={28} />
      <DiagramBoundary
        height={264}
        label="PLATFORM CONTROL"
        labelWidth={188}
        width={800}
        x={20}
        y={155}
      />
      <DiagramBoundary
        height={328}
        label="WORKLOAD AND DATA CAPABILITIES"
        labelWidth={310}
        width={800}
        x={20}
        y={439}
      />
      <DiagramSectionLabel label="FOUNDATION" lineTo={812} x={28} y={792} />

      <DiagramNode detail="operators" height={82} icon={Users} title="Users" tone="external" width={180} x={30} y={50} />
      <DiagramNode detail="console · admin · CLI" height={82} icon={AppWindow} title="Access surfaces" width={250} x={270} y={50} />
      <DiagramNode detail={["Kubernetes", "backend APIs"]} height={82} icon={Webhook} title="Platform APIs" width={220} x={580} y={50} />

      <DiagramNode icon={Settings2} detail="reconciliation" height={72} title="Kube-DC controllers" tone="accent" width={240} x={300} y={185} />
      <DiagramNode tile icon={ShieldCheck} detail={["Organizations", "Projects · RBAC · VPC"]} height={106} title="Governance" width={210} x={20} y={295} />
      <DiagramNode tile icon={Fingerprint} detail="Keycloak · RBAC" height={106} title="Identity" width={165} x={245} y={295} />
      <DiagramNode tile icon={ShieldCheck} detail={["OpenBao", "certificates"]} height={106} title="Security" width={165} x={430} y={295} />
      <DiagramNode tile icon={ChartNoAxesCombined} detail={["Grafana · Mimir", "Loki"]} height={106} title="Observability" width={210} x={610} y={295} />

      <DiagramNode tile detail={["Kube-OVN · Multus", "Envoy Gateway"]} height={106} icon={Route} title="Networking" width={220} x={60} y={504} />
      <DiagramNode tile detail="KubeVirt · CDI" height={106} icon={VirtualMachine} title="Compute" width={220} x={310} y={504} />
      <DiagramNode tile detail={["CSI · Rook Ceph", "managed services"]} height={106} icon={ServiceGrid} title="Data services" width={220} x={560} y={504} />
      <DiagramNode icon={Container} detail={["backing namespace", "Organization + Project"]} height={82} title="Project workloads" width={220} x={180} y={652} />
      <DiagramNode detail={["separate API", "authorization · CNI"]} height={82} icon={ManagedCluster} title="Managed Clusters" width={300} x={450} y={652} />

      <DiagramNode detail={["desired state", "installation"]} height={82} icon={GitBranch} title="Fleet + Flux" tone="source" width={190} x={20} y={807} />
      <DiagramNode detail="platform execution plane" height={72} icon={ManagedCluster} title="Management cluster" tone="accent" width={300} x={270} y={807} />
      <DiagramNode detail={["physical or cloud", "compute · networks · storage"]} height={82} icon={Cloud} title="Infrastructure" tone="external" width={300} x={270} y={902} />
    </ExplainerDiagram>
  );
}
