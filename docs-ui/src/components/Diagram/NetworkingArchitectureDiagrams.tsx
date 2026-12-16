import {Cloud, Container, Globe, Network, Route, Users} from 'lucide-react';
import {
  DiagramBoundary,
  DiagramEdge,
  DiagramNode,
  DiagramSectionLabel,
  ExplainerDiagram,
} from './index';

export function PhysicalNetworkDiagram(): React.JSX.Element {
  return (
    <ExplainerDiagram
      caption="Provider networks bind installation-specific private or public segments to eligible-node OVS bridges; Kube-OVN owns the logical attachment and routing."
      description="Optional private and public provider segments converge on a Kube-OVN ProviderNetwork. The ProviderNetwork attaches to an OVS bridge on eligible nodes, and OVS connects those segments to OVN logical routers."
      diagramId="physical-network-explainer"
      minWidth={840}
      title="External provider network attachment"
      viewBox="0 0 840 354"
    >
      <DiagramEdge points={[[250, 112], [270, 112], [270, 177], [300, 177]]} kind="data" />
      <DiagramEdge points={[[250, 262], [270, 262], [270, 177], [300, 177]]} kind="data" />
      <DiagramEdge d="M490 177 H510" kind="data" />
      <DiagramEdge d="M690 177 H710" kind="data" />
      <DiagramSectionLabel label="DATACENTER OR CLOUD FABRIC" lineTo={812} x={28} y={28} />
      <DiagramNode detail={["optional private", "VLAN / routed"]} height={85} icon={Cloud} title="Cloud segment" tone="external" width={220} x={30} y={71} />
      <DiagramNode detail={["optional public", "routed pool"]} height={82} icon={Globe} title="Public segment" tone="external" width={220} x={30} y={221} />
      <DiagramNode tile icon={Network} detail="Kube-OVN" height={106} title="ProviderNetwork" tone="accent" width={190} x={300} y={124} />
      <DiagramNode tile icon={Network} detail={["eligible nodes", "bridge attachment"]} height={106} title="OVS bridge" width={180} x={510} y={124} />
      <DiagramNode tile icon={Route} detail="OVN" height={106} title="Routers" width={110} x={710} y={124} />
    </ExplainerDiagram>
  );
}

export function OvnLogicalNetworkDiagram(): React.JSX.Element {
  return (
    <ExplainerDiagram
      caption="Each Project has its own VPC and creator-supplied workload subnet. Its default EIP and SNAT use the selected external network; public EIPs, FIPs, and Services are optional explicit paths."
      description="Pods and virtual machines attach to the Project workload subnet and Project logical router inside the Project VPC. The router uses the configured cloud network for the default EIP and outbound SNAT. When configured, an optional public EIP, Floating IP, or LoadBalancer Service can use the public external network. Platform Pods and Services remain in the separate management VPC."
      diagramId="ovn-logical-network-explainer"
      minWidth={900}
      title="Management and Project network isolation"
      viewBox="0 0 900 544"
    >
      <DiagramEdge d="M200 287 H220" />
      <DiagramEdge d="M370 287 H390" />
      <DiagramEdge points={[[580, 273.9], [620, 273.9], [620, 247], [670, 247]]} kind="data" />
      <DiagramEdge points={[[580, 300.1], [620, 300.1], [620, 377], [670, 377]]} kind="asynchronous" />
      <DiagramBoundary height={326.8} kind="network" label="PROJECT VPC · ISOLATED WORKLOAD NETWORK" labelWidth={350} width={580} x={20} y={147.2} />
      <DiagramBoundary height={458} label="MANAGEMENT VPC" labelWidth={180} width={230} x={650} y={36} />
      <DiagramNode tile detail="Pods + VMs" height={88} icon={Container} title="Workloads" width={160} x={40} y={243} />
      <DiagramNode tile icon={Network} detail="spec.cidrBlock" height={88} title="Project subnet" width={150} x={220} y={243} />
      <DiagramNode tile icon={Route} detail="controlled routing" height={88} title="Logical router" width={190} x={390} y={243} />
      <DiagramNode tile icon={Network} detail={["platform Pods", "Services"]} height={106} title="Platform network" width={190} x={670} y={82} />
      <DiagramNode detail={["ext-cloud", "EIP · SNAT"]} height={88.9} icon={Cloud} title="Cloud network" width={190} x={670} y={206} />
      <DiagramNode detail={["ext-public", "EIP · FIP · LB"]} height={82} icon={Globe} title="Public network" width={190} x={670} y={336} />
    </ExplainerDiagram>
  );
}

export function EnvoyGatewayDiagram(): React.JSX.Element {
  return (
    <ExplainerDiagram
      caption="Envoy Gateway performs hostname-based routing only after DNS and the provider path make its listener reachable. Route, certificate, Service, and workload health remain separate checks."
      description="A client reaches the Envoy Gateway listener through DNS and a reachable provider path. Envoy matches a Gateway API hostname and route, forwards to a Kubernetes Service, and the Service sends the request to a Project workload."
      diagramId="envoy-gateway-explainer"
      minWidth={900}
      title="Envoy Gateway request flow"
      viewBox="0 0 900 304"
    >
      <DiagramEdge d="M170 144 H190" label="DNS + provider path" labelWidth={138} labelX={180} labelY={72} />
      <DiagramEdge d="M380 144 H400" label="hostname match" labelWidth={110} labelX={390} labelY={72} />
      <DiagramEdge d="M560 144 H580" />
      <DiagramEdge d="M740 144 H760" />
      <DiagramSectionLabel label="HOSTNAME-BASED APPLICATION TRAFFIC" lineTo={872} x={28} y={28} />
      <DiagramNode tile icon={Users} detail={['external', 'request']} height={106} title="Client" tone="external" width={150} x={20} y={91} />
      <DiagramNode tile icon={Route} detail={['HTTP · HTTPS', 'gRPC']} height={106} title="Envoy listener" tone="accent" width={190} x={190} y={91} />
      <DiagramNode tile detail="Gateway API" height={106} icon={Route} title="Route" width={160} x={400} y={91} />
      <DiagramNode tile icon={Network} detail={['cluster', 'service']} height={106} title="Service" width={160} x={580} y={91} />
      <DiagramNode tile icon={Container} detail="Project" height={106} title="Workload" width={120} x={760} y={91} />
    </ExplainerDiagram>
  );
}
