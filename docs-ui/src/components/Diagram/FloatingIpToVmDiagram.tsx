import {ArrowLeftRight, Globe} from 'lucide-react';
import {VirtualMachine} from '../Workspace/product';
import {
  DiagramCallout,
  DiagramEdge,
  DiagramNode,
  DiagramSectionLabel,
  ExplainerDiagram,
} from './index';

import {StackedFlow, type FlowStep} from './FlowDiagram';

const internet: FlowStep = {
  title: 'Internet',
  detail: 'Routed traffic',
  icon: Globe,
  tone: 'external',
};
const address: FlowStep = {
  title: 'Floating IP',
  detail: ['ubuntu-fip', '203.0.113.10'],
  icon: ArrowLeftRight,
  tone: 'accent',
};
const vm: FlowStep = {
  title: 'Virtual machine',
  detail: ['ubuntu · vpc_net_0', '10.0.0.153'],
  icon: VirtualMachine,
};
const translation = '1:1 NAT · all ports';

export default function FloatingIpToVmDiagram(): React.JSX.Element {
  return (
    <ExplainerDiagram
      compact={
        <StackedFlow
          sectionLabel="ACME / PRODUCTION"
          steps={[internet, address, vm]}
          relationships={[{bidirectional: true}, {bidirectional: true, label: translation}]}
        />
      }
      caption="OVN translates traffic in both directions. The guest keeps its private IP address and the VM’s firewall rules still apply."
      description="External traffic reaches Floating IP ubuntu-fip with public address 203.0.113.10 in Organization acme and Project production. One-to-one NAT maps all ports to 10.0.0.153 on VM ubuntu."
      diagramId="fip-to-vm-explainer"
      title="How a Floating IP reaches a virtual machine"
      viewBox="0 0 900 288"
    >
      <DiagramEdge bidirectional d="M198 124 H270" kind="data" />
      <DiagramEdge
        bidirectional
        d="M502 124 H658"
        kind="data"
        label={translation}
        labelWidth={130}
        labelX={580}
        labelY={107}
      />
      <DiagramSectionLabel label="EXTERNAL NETWORK" lineTo={198} x={16} y={28} />
      <DiagramSectionLabel label="ACME  /  PRODUCTION" lineTo={884} x={270} y={28} />
      <DiagramNode {...internet} height={98} width={182} x={16} y={75} />
      <DiagramNode {...address} height={98} width={232} x={270} y={75} />
      <DiagramNode {...vm} height={98} width={226} x={658} y={75} />
      <DiagramCallout
        title="The platform maps the public address at the network edge."
        detail="In the acme-production namespace, the VM receives traffic on its existing private interface."
        height={70}
        width={868}
        x={16}
        y={204}
      />
    </ExplainerDiagram>
  );
}
