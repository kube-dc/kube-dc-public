import KeycloakIcon from '../../../../docs/diagrams/icons/keycloak.svg';
import {BlockStorage, VirtualMachine} from '../Workspace/product';
import {Layers, Boxes, Building2, Cloud, Container, Folder, Network, Settings2, Users, Webhook} from 'lucide-react';
import {
  DiagramBoundary,
  DiagramEdge,
  DiagramNode,
  DiagramSectionLabel,
  ExplainerDiagram,
} from './index';

export function IdentityTenancyDiagram(): React.JSX.Element {
  return (
    <ExplainerDiagram
      caption="Acme owns both Projects. The dashed lines show how one group grants developers read access in production and deployment access in development."
      description="An Organization member signs in through Keycloak. The Kubernetes API checks the user's group claims and role bindings. Acme's engineering group has the user role in production and the developer role in development. Each Project has its own backing namespace and workloads."
      diagramId="identity-tenancy-explainer"
      minWidth={840}
      title="Identity and Project access"
      viewBox="0 0 840 642"
    >
      <DiagramEdge d="M248 88 H306" kind="data" />
      <DiagramEdge d="M534 88 H592" kind="data" />
      <DiagramEdge points={[[420, 256], [420, 278], [118, 278], [118, 428]]} />
      <DiagramEdge points={[[420, 256], [420, 278], [722, 278], [722, 428]]} />
      <DiagramEdge d="M420 256 V300" />
      <DiagramEdge points={[[420, 370], [420, 399], [302, 399], [302, 428]]} kind="control" />
      <DiagramEdge points={[[420, 370], [420, 399], [538, 399], [538, 428]]} kind="control" />
      <DiagramEdge d="M210 498 V538" />
      <DiagramEdge d="M630 498 V538" />

      <DiagramSectionLabel label="SIGN-IN" lineTo={820} x={20} y={22} />
      <DiagramNode icon={Users} title="Member" detail="Signs in to Acme" tone="external" width={228} height={70} x={20} y={53} />
      <DiagramNode icon={KeycloakIcon} title="Keycloak" detail="Issues group claims" width={228} height={70} x={306} y={53} />
      <DiagramNode icon={Webhook} title="Kubernetes API" detail="Checks permissions" width={228} height={70} x={592} y={53} />
      <DiagramSectionLabel label="PROJECT ACCESS" lineTo={820} x={20} y={156} />
      <DiagramNode icon={Building2} title="Organization" detail="Acme · shared membership and quota" tone="external" width={340} height={70} x={250} y={186} />
      <DiagramNode icon={Users} title="Organization Group" detail="Engineering · Project role assignments" tone="accent" width={340} height={70} x={250} y={300} />
      <DiagramNode icon={Folder} title="Production Project" detail="User role · read workloads and logs" width={340} height={70} x={40} y={428} />
      <DiagramNode icon={Folder} title="Development Project" detail="Developer role · deploy and update" width={340} height={70} x={460} y={428} />
      <DiagramNode icon={Layers} title="Production workloads" detail="Namespace · acme-production" width={340} height={70} x={40} y={538} />
      <DiagramNode icon={Layers} title="Development workloads" detail="Namespace · acme-development" width={340} height={70} x={460} y={538} />
    </ExplainerDiagram>
  );
}

export function VirtualizationResourceDiagram(): React.JSX.Element {
  return (
    <ExplainerDiagram
      caption="KubeVirt reconciles the VM runtime, CDI provisions the persistent disk, and Kube-OVN attaches the VM to its Project VPC; all branches originate from the Project VirtualMachine resource."
      description="A user creates a VirtualMachine through the console, kubectl, or virtctl. KubeVirt controllers reconcile the VirtualMachine and VirtualMachineInstance, which runs in a virt-launcher Pod using QEMU and the guest operating system. The VirtualMachine also references a CDI DataVolume backed by a PersistentVolumeClaim and the Project default network connected to the Project VPC."
      diagramId="virtualization-resource-explainer"
      minWidth={840}
      title="Kube-DC virtual machine resource flow"
      viewBox="0 0 840 654"
    >
      <DiagramEdge d="M250 94 H300" />
      <DiagramEdge d="M540 94 H590" kind="control" />
      <DiagramEdge points={[[700, 128], [700, 158], [440, 158], [440, 200]]} kind="control" />
      <DiagramEdge points={[[440, 272], [440, 294], [140, 294], [140, 350]]} />
      <DiagramEdge d="M440 272 V350" />
      <DiagramEdge points={[[440, 272], [440, 294], [700, 294], [700, 350]]} />
      <DiagramEdge d="M140 438 V461" />
      <DiagramEdge d="M140 549 V572" />
      <DiagramEdge d="M440 438 V461" />
      <DiagramEdge d="M700 438 V461" />
      <DiagramEdge d="M255 505 H325" kind="control" />

      <DiagramSectionLabel label="RESOURCE ENTRY" lineTo={812} x={28} y={28} />
      <DiagramNode detail="console or CLI" height={68} icon={Users} title="User" tone="external" width={220} x={30} y={60} />
      <DiagramNode detail="runtime reconciler" height={68} icon={Settings2} title="KubeVirt controllers" width={240} x={300} y={60} />
      <DiagramNode detail="disk provisioner" height={68} icon={Settings2} title="CDI" width={220} x={590} y={60} />
      <DiagramNode detail="Project VM specification" height={72} icon={VirtualMachine} title="VirtualMachine" tone="accent" width={280} x={300} y={200} />

      <DiagramBoundary height={339} label="RUNTIME" labelWidth={110} width={240} x={20} y={305} />
      <DiagramBoundary height={339} label="STORAGE" labelWidth={110} width={240} x={320} y={305} />
      <DiagramBoundary height={339} kind="network" label="NETWORK" labelWidth={110} width={240} x={580} y={305} />
      <DiagramNode tile icon={VirtualMachine} detail="KubeVirt runtime" height={88} title="VirtualMachineInstance" width={230} x={25} y={350} />
      <DiagramNode tile icon={Container} detail="VM process Pod" height={88} title="virt-launcher Pod" width={230} x={25} y={461} />
      <DiagramNode icon={VirtualMachine} detail="QEMU + guest OS" height={60} title="Guest runtime" width={230} x={25} y={572} />
      <DiagramNode tile icon={BlockStorage} detail="CDI source" height={88} title="DataVolume" width={230} x={325} y={350} />
      <DiagramNode tile icon={BlockStorage} detail="persistent disk" height={88} title="PersistentVolumeClaim" width={230} x={325} y={461} />
      <DiagramNode tile icon={Network} detail="NAD" height={88} title="Project default network" width={230} x={585} y={350} />
      <DiagramNode tile icon={Network} detail="isolated routing" height={88} title="Project VPC" width={230} x={585} y={461} />
    </ExplainerDiagram>
  );
}

export function InstallationNetworkDiagram(): React.JSX.Element {
  return (
    <ExplainerDiagram
      caption="The management network carries node and platform traffic; optional provider networks are separate data paths that Kube-OVN connects to each Project VPC and its workloads."
      description="The installation management network carries node, Kubernetes API, etcd, and SSH traffic. Optional ext-cloud and ext-public provider networks attach to Kube-OVN. Kube-OVN connects the selected provider paths to an isolated Project VPC and workload subnet containing Pods, virtual machines, and Managed Cluster workers."
      diagramId="installation-network-explainer"
      minWidth={840}
      title="Kube-DC installation network model"
      viewBox="0 0 840 374"
    >
      <DiagramEdge points={[[250, 112], [285, 112], [285, 187], [330, 187]]} kind="control" />
      <DiagramEdge points={[[250, 262], [285, 262], [285, 187], [330, 187]]} kind="data" />
      <DiagramEdge d="M500 187 H520" />
      <DiagramEdge d="M680 187 H700" />
      <DiagramSectionLabel label="INSTALLATION NETWORK PATHS" lineTo={812} x={28} y={28} />
      <DiagramNode icon={Network} detail={['node · API · etcd', 'SSH traffic']} height={82} title="Management network" width={230} x={20} y={71} />
      <DiagramNode icon={Cloud} detail={['ext-cloud · ext-public', 'optional']} height={82} title="Provider networks" tone="external" width={230} x={20} y={221} />
      <DiagramNode tile icon={Boxes} detail="network control" height={106} title="Kube-OVN" tone="accent" width={170} x={330} y={134} />
      <DiagramNode tile icon={Network} detail="VPC + subnet" height={106} title="Project network" width={160} x={520} y={134} />
      <DiagramNode tile icon={Container} detail={['Pods · VMs', 'workers']} height={106} title="Workloads" width={120} x={700} y={134} />
    </ExplainerDiagram>
  );
}
