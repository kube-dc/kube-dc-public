import {Container, Globe, Network, Route} from 'lucide-react';
import {
  DiagramBoundary,
  DiagramCallout,
  DiagramEdge,
  DiagramNode,
  DiagramSectionLabel,
  ExplainerDiagram,
} from './index';

export default function RoutedNetworkDiagram(): React.JSX.Element {
  return (
    <ExplainerDiagram
      caption="A whole Project VPC—not a second workload interface—reaches only operator-approved remote prefixes through redundant managed gateways. BGP remains platform-managed, while the Project's default Internet path stays unchanged."
      description="Workloads in Project production use VPC 10.0.0.0/24. The Project VPC router sends approved remote destinations through two managed routing gateway replicas in active and standby mode. Those gateways exchange the Project CIDR and approved prefix 198.51.100.0/24 over eBGP with an external router or firewall. Other traffic continues through the Project's existing default gateway to the Internet. If no managed gateway has a healthy approved route, remote-destination traffic fails closed instead of falling through to the Internet path."
      diagramId="routed-network-explainer"
      minWidth={900}
      textScale={0.92}
      title="Project VPC connected to an approved remote network with BGP"
      viewBox="0 0 970 534"
    >
      <DiagramEdge d="M200 171 H230" kind="data" />
      <DiagramEdge d="M410 171 H465" kind="data" />
      <DiagramEdge
        bidirectional
        d="M645 140 H765"
        kind="control"
        label="eBGP"
        labelWidth={54}
        labelX={705}
        labelY={112}
      />
      <DiagramEdge d="M645 198 H765" kind="data" />
      <DiagramEdge
        d="M850 222 V294"
        kind="data"
      />
      <DiagramEdge d="M320 222 V294" kind="asynchronous" />
      <DiagramEdge d="M410 338 H465" kind="data" />
      <DiagramSectionLabel label="PROJECT VPC TO AN APPROVED REMOTE NETWORK" lineTo={942} x={28} y={28} />
      <DiagramBoundary height={204} kind="network" label="PROJECT PRODUCTION · VPC 10.0.0.0/24" labelWidth={340} width={410} x={20} y={60} />
      <DiagramBoundary height={204} label="KUBE-DC ROUTING" labelWidth={145} width={215} x={450} y={60} />
      <DiagramBoundary height={364} kind="network" label="ROUTED DOMAIN" labelWidth={156} width={200} x={750} y={60} />
      <DiagramNode tile detail="Pods + VMs" height={102} icon={Container} title="Workloads" width={160} x={40} y={120} />
      <DiagramNode tile detail={['approved routes', 'default separate']} height={102} icon={Route} title="VPC router" tone="accent" width={180} x={230} y={120} />
      <DiagramNode tile detail={['two replicas', 'active · standby']} height={102} icon={Network} title="BGP pair" width={180} x={465} y={120} />
      <DiagramNode tile detail={['router / FW', 'managed policy']} height={102} icon={Network} title="Edge peer" tone="external" width={170} x={765} y={120} />
      <DiagramNode tile detail="198.51.100.0/24" height={88} icon={Network} title="Approved CIDR" tone="external" width={170} x={765} y={294} />
      <DiagramNode tile detail="existing gateway" height={88} icon={Globe} title="Default path" width={180} x={230} y={294} />
      <DiagramNode tile detail="SNAT unchanged" height={88} icon={Globe} title="Internet" tone="external" width={180} x={465} y={294} />
      <DiagramCallout
        detail="Approved remote destinations fail closed; other traffic keeps the default Internet path."
        height={64}
        title="Separate paths by destination"
        width={890}
        x={40}
        y={444}
      />
    </ExplainerDiagram>
  );
}
