import FluxIcon from '../../../../docs/diagrams/icons/flux.svg';
import {BlockStorage, VirtualMachine} from '../Workspace/product';
import {ChartNoAxesCombined, Fingerprint, GitBranch, Route, Settings2, ShieldCheck, Terminal, Users, Webhook} from 'lucide-react';
import {
  DiagramBoundary,
  DiagramEdge,
  DiagramNode,
  DiagramSectionLabel,
  ExplainerDiagram,
} from './index';

export default function ManagementPlaneDiagram(): React.JSX.Element {
  return (
    <ExplainerDiagram
      diagramId="management-plane-explainer"
      caption="The installation loop and runtime reconciliation loop are separate: Fleet and Flux install and configure the management cluster; Kube-DC controllers reconcile product resources through the management APIs."
      description="Users and operators access Kube-DC through the console, admin console, or CLI. These access surfaces call Kubernetes and backend APIs. The APIs feed Kube-DC controllers, which reconcile Keycloak; Kube-OVN, Multus, and Envoy Gateway; KubeVirt, Kamaji, and Cluster API; CSI and Rook Ceph; OpenBao, External Secrets, and cert-manager; and Grafana, Mimir, and Loki. Separately, the Fleet repository supplies desired installation state to Flux, which installs and configures the management cluster."
      minWidth={840}
      title="Kube-DC management plane"
      viewBox="0 0 840 730"
    >
      <DiagramEdge d="M250 96 H300" />
      <DiagramEdge points={[[455, 132], [455, 175], [395, 175], [395, 230]]} />
      <DiagramEdge d="M530 266 H560" />

      <DiagramEdge
        points={[[680, 302], [680, 324], [540, 324], [540, 560]]}
        directed={false}
        kind="asynchronous"
      />
      <DiagramEdge points={[[540, 342], [375, 342], [375, 365]]} kind="asynchronous" />
      <DiagramEdge points={[[540, 342], [695, 342], [695, 365]]} kind="asynchronous" />
      <DiagramEdge points={[[540, 452], [375, 452], [375, 475]]} kind="asynchronous" />
      <DiagramEdge points={[[540, 452], [695, 452], [695, 475]]} kind="asynchronous" />
      <DiagramEdge points={[[540, 560], [375, 560], [375, 585]]} kind="asynchronous" />
      <DiagramEdge points={[[540, 560], [695, 560], [695, 585]]} kind="asynchronous" />

      <DiagramEdge
        d="M115 432 V505"
        kind="control"
        label="desired state"
        labelWidth={108}
        labelX={177}
        labelY={466}
      />
      <DiagramEdge d="M210 546 H240" kind="control" />

      <DiagramSectionLabel label="ACCESS PATH" lineTo={820} x={20} y={30} />
      <DiagramSectionLabel label="INSTALLATION CONTROL" x={20} y={330} />
      <DiagramBoundary
        height={520}
        label="PLATFORM"
        labelWidth={102}
        width={580}
        x={240}
        y={180}
      />

      <DiagramNode
        detail="platform consumers"
        height={72}
        icon={Users}
        title="Users and operators"
        tone="external"
        width={230}
        x={20}
        y={60}
      />
      <DiagramNode
        detail="access surfaces"
        height={72}
        icon={Terminal}
        title="Console, admin console, CLI"
        width={310}
        x={300}
        y={60}
      />
      <DiagramNode
        detail="Kubernetes + backend"
        height={72}
        icon={Webhook}
        title="Platform APIs"
        width={270}
        x={260}
        y={230}
      />
      <DiagramNode
        detail="reconciliation"
        height={72}
        icon={Settings2}
        title="Kube-DC controllers"
        tone="accent"
        width={240}
        x={560}
        y={230}
      />

      <DiagramNode
        detail="Keycloak"
        height={82}
        icon={Fingerprint}
        title="Identity"
        width={230}
        x={260}
        y={365}
      />
      <DiagramNode
        detail={["Kube-OVN · Multus", "Envoy Gateway"]}
        height={82}
        icon={Route}
        title="Networking"
        width={210}
        x={590}
        y={365}
      />
      <DiagramNode
        detail={["KubeVirt · Kamaji", "Cluster API"]}
        height={82}
        icon={VirtualMachine}
        title="Compute"
        width={230}
        x={260}
        y={475}
      />
      <DiagramNode
        detail={["CSI", "Rook Ceph"]}
        height={82}
        icon={BlockStorage}
        title="Storage"
        tone="storage"
        width={210}
        x={590}
        y={475}
      />
      <DiagramNode
        detail={["OpenBao", "External Secrets", "cert-manager"]}
        height={96}
        icon={ShieldCheck}
        title="Security"
        width={230}
        x={260}
        y={585}
      />
      <DiagramNode
        detail={["Grafana · Mimir", "Loki"]}
        height={82}
        icon={ChartNoAxesCombined}
        title="Observability"
        width={210}
        x={590}
        y={585}
      />

      <DiagramNode
        detail="desired state"
        height={72}
        icon={GitBranch}
        title="Fleet repo"
        tone="source"
        width={190}
        x={20}
        y={360}
      />
      <DiagramNode
        detail={["installs +", "configures"]}
        height={82}
        icon={FluxIcon}
        title="Flux"
        tone="external"
        width={190}
        x={20}
        y={505}
      />
    </ExplainerDiagram>
  );
}
