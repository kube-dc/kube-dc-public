import {ManagedCluster, VirtualMachine} from '../Workspace/product';
import {AppWindow, ArrowLeftRight, CircleX, Cloud, Container, Database, Folder, GitBranch, Globe, Network, Plus, RefreshCw, Route, Settings2, Users} from 'lucide-react';
import {
  DiagramBoundary,
  DiagramCallout,
  DiagramEdge,
  DiagramNode,
  DiagramSectionLabel,
  ExplainerDiagram,
} from './index';

export function GitOpsProjectMappingDiagram(): React.JSX.Element {
  return (
    <ExplainerDiagram
      caption="The external delivery platform holds an independently scoped credential for each target Project; each credential is constrained to that Project's generated backing namespace."
      description="One external CI or GitOps delivery platform targets three Kube-DC Projects. The development credential maps to acme-development, the staging credential maps to acme-staging, and the production credential maps to acme-production. No target is granted cluster-admin or cross-namespace access."
      diagramId="gitops-project-mapping-explainer"
      minWidth={840}
      title="External GitOps controller Project mapping"
      viewBox="0 0 840 380"
    >
      <DiagramEdge points={[[420, 130], [420, 166], [145, 166], [145, 214]]} kind="control" />
      <DiagramEdge d="M420 130 V214" kind="control" />
      <DiagramEdge points={[[420, 130], [420, 166], [695, 166], [695, 214]]} kind="control" />
      <DiagramSectionLabel label="EXPLICIT PROJECT-SCOPED TARGETS" lineTo={812} x={28} y={28} />
      <DiagramNode detail="external CI / GitOps" height={78} icon={GitBranch} title="Delivery platform" tone="source" width={300} x={270} y={52} />
      <DiagramNode icon={Folder} detail="acme-development" height={82} title="Project: development" width={250} x={20} y={214} />
      <DiagramNode icon={Folder} detail="acme-staging" height={82} title="Project: staging" width={250} x={295} y={214} />
      <DiagramNode icon={Folder} detail="acme-production" height={82} title="Project: production" tone="accent" width={250} x={570} y={214} />
      <DiagramCallout detail="One scoped credential per target; reject cluster-scoped objects." height={64} title="Automation boundary" width={620} x={110} y={306} />
    </ExplainerDiagram>
  );
}

export function VlanWorkloadTopologyDiagram(): React.JSX.Element {
  return (
    <ExplainerDiagram
      caption="The Project VPC interface retains the default route; the secondary net1 interface carries only traffic for the attached physical VLAN and its datacenter devices."
      description="A Pod or virtual machine in the acme-production backing namespace has two network interfaces. eth0 uses address 10.0.0.15/24 on the Project VPC and remains the default route. net1 uses address 192.0.2.30/24 on datacenter VLAN 4014 and has no default route. The tagged VLAN reaches a storage array at 192.0.2.10 and an appliance at 192.0.2.11."
      diagramId="vlan-workload-topology-explainer"
      minWidth={840}
      title="Project workload with a datacenter VLAN"
      viewBox="0 0 840 470"
    >
      <DiagramEdge points={[[420, 174], [420, 196], [210, 196], [210, 216]]} />
      <DiagramEdge points={[[420, 174], [420, 196], [630, 196], [630, 216]]} kind="data" />
      <DiagramEdge d="M630 298 V340" kind="data" />
      <DiagramBoundary height={265} label="PROJECT · ACME-PRODUCTION" labelWidth={260} width={800} x={20} y={50} />
      <DiagramNode detail="Pod or VM" height={78} icon={Container} title="Workload" tone="accent" width={280} x={280} y={96} />
      <DiagramNode detail={['eth0 · 10.0.0.15/24', 'DEFAULT ROUTE']} height={82} icon={Network} title="Project VPC" width={300} x={60} y={216} />
      <DiagramNode detail={['net1 · 192.0.2.30/24', 'no default route']} height={82} icon={Network} title="VLAN interface" width={300} x={480} y={216} />
      <DiagramNode icon={Cloud} detail={['802.1Q VLAN 4014', 'storage · appliance']} height={92} title="Physical segment" tone="external" width={420} x={420} y={340} />
    </ExplainerDiagram>
  );
}

export function ProjectPrivateNetworkDiagram(): React.JSX.Element {
  return (
    <ExplainerDiagram
      caption="All Project workloads draw private addresses from the Project subnet; the VPC router applies Project routing and SNAT before traffic reaches the selected cloud or public gateway EIP."
      description="Project production maps to backing namespace acme-production and contains subnet 10.0.0.0/24. Virtual machines ubuntu and debian and Pod nginx receive private addresses from that subnet. The subnet attaches to the Project VPC router. The router applies source NAT to the default gateway EIP on the configured cloud or public external network."
      diagramId="project-private-network-explainer"
      minWidth={840}
      title="Project VPC and default gateway"
      viewBox="0 0 840 516"
    >
      <DiagramEdge points={[[200, 238], [230, 238], [230, 346], [280, 346]]} />
      <DiagramEdge d="M420 282 V310" />
      <DiagramEdge points={[[640, 238], [610, 238], [610, 346], [560, 346]]} />
      <DiagramEdge d="M420 412 V434" kind="data" />
      <DiagramBoundary height={416} kind="network" label="PROJECT PRODUCTION · VPC 10.0.0.0/24" labelWidth={390} width={800} x={20} y={50} />
      <DiagramNode tile detail="10.0.0.10" height={88} icon={VirtualMachine} title="VM: ubuntu" width={180} x={20} y={194} />
      <DiagramNode tile detail="10.0.0.11" height={88} icon={VirtualMachine} title="VM: debian" width={180} x={330} y={194} />
      <DiagramNode tile detail="10.0.0.20" height={88} icon={Container} title="Pod: nginx" width={180} x={640} y={194} />
      <DiagramNode detail="SNAT · Project routing" height={102} icon={Route} title="VPC router" tone="accent" width={280} x={280} y={310} />
      <DiagramNode detail="cloud or public" height={72} icon={Route} title="Default gateway EIP" width={280} x={280} y={434} />
    </ExplainerDiagram>
  );
}

export function ManagedClusterTopologyDiagram(): React.JSX.Element {
  return (
    <ExplainerDiagram
      caption="KdcCluster owns a Kamaji control plane, datastore, worker MachineDeployment, and CCM inside the Project infrastructure namespace; users reach a separate tenant Kubernetes API and run workloads on its workers."
      description="In the acme-production Project infrastructure namespace, KdcCluster dev owns a LoadBalancer Service for the API, a Kamaji TenantControlPlane with API server, scheduler, and controller-manager Pods, a KdcClusterDatastore backed by an etcd StatefulSet, a worker MachineDeployment backed by KubeVirt virtual machines, and a CCM Deployment. Together these resources create Managed Cluster dev with three workers and a separate Kubernetes API for tenant Deployments, Services, and persistent volume claims."
      diagramId="managed-cluster-topology-explainer"
      minWidth={960}
      textScale={1.08}
      title="KubeVirt-backed Managed Cluster topology"
      viewBox="0 0 960 750"
    >
      <DiagramEdge points={[[480, 162], [480, 190], [150, 190], [150, 230]]} />
      <DiagramEdge points={[[480, 162], [480, 190], [375, 190], [375, 230]]} />
      <DiagramEdge points={[[480, 162], [480, 190], [590, 190], [590, 230]]} />
      <DiagramEdge points={[[480, 162], [480, 190], [805, 190], [805, 230]]} />
      <DiagramEdge points={[[375, 342], [375, 360], [370, 360], [370, 380]]} />
      <DiagramEdge points={[[590, 342], [590, 360], [690, 360], [690, 380]]} />
      <DiagramEdge d="M480 472 V530" />
      <DiagramBoundary height={480} label="MANAGEMENT CLUSTER · ACME-PRODUCTION" labelWidth={410} width={920} x={20} y={50} />
      <DiagramNode detail="dev" height={72} icon={ManagedCluster} title="KdcCluster" tone="accent" width={260} x={350} y={90} />
      <DiagramNode tile icon={Network} detail={['dev-cp', 'LoadBalancer API']} height={112} title="Control-plane Service" width={220} x={40} y={230} />
      <DiagramNode tile icon={ManagedCluster} detail="Kamaji" height={112} title="TenantControlPlane" width={200} x={275} y={230} />
      <DiagramNode tile detail="dev-etcd" height={112} icon={Database} title="Datastore" width={200} x={490} y={230} />
      <DiagramNode tile icon={Settings2} detail="kccm-dev" height={112} title="CCM Deployment" width={200} x={705} y={230} />
      <DiagramNode detail={['API server · scheduler', 'controller-manager Pods']} height={92} icon={Container} title="Control-plane Pods" width={300} x={220} y={380} />
      <DiagramNode detail={['etcd StatefulSet', 'persistent storage']} height={92} icon={Database} title="etcd cluster" tone="storage" width={300} x={540} y={380} />
      <DiagramBoundary height={170} kind="network" label="MANAGED CLUSTER DEV · SEPARATE API" labelWidth={350} width={920} x={20} y={550} />
      <DiagramNode detail={['worker-1 · worker-2', 'worker-3 · KubeVirt VMs']} height={92} icon={Container} title="Worker MachineDeployment" width={380} x={70} y={590} />
      <DiagramNode detail={['Deployments · Services', 'PVCs']} height={92} icon={AppWindow} title="Tenant workloads" width={380} x={510} y={590} />
    </ExplainerDiagram>
  );
}

export function ExposureConflictDiagram(): React.JSX.Element {
  return (
    <ExplainerDiagram
      caption="This is an unsupported mixed-gateway combination: a public FIP forces the workload's return path toward the public gateway while the cloud LoadBalancer expects the cloud gateway."
      description="One Pod or virtual machine at internal address 10.0.0.30 is simultaneously selected by a public Floating IP and a cloud-network LoadBalancer Service. The public FIP creates source-based routing toward public gateway 198.51.100.1, while the cloud LoadBalancer expects return traffic through cloud gateway 100.65.0.1. The conflicting asymmetric paths break the service."
      diagramId="exposure-conflict-explainer"
      minWidth={840}
      title="Public FIP and cloud LoadBalancer conflict"
      viewBox="0 0 840 390"
    >
      <DiagramEdge points={[[420, 152], [420, 184], [210, 184], [210, 224]]} kind="data" />
      <DiagramEdge points={[[420, 152], [420, 184], [630, 184], [630, 224]]} kind="control" />
      <DiagramSectionLabel label="UNSUPPORTED ASYMMETRIC RETURN PATHS" lineTo={812} x={28} y={28} />
      <DiagramNode detail="10.0.0.30" height={82} icon={Container} title="Pod or VM" tone="accent" width={280} x={280} y={70} />
      <DiagramNode detail={['public FIP', 'gateway 198.51.100.1']} height={92} icon={Globe} title="Public path" width={340} x={40} y={224} />
      <DiagramNode detail={['cloud LoadBalancer', 'gateway 100.65.0.1']} height={92} icon={Cloud} title="Cloud path" width={340} x={460} y={224} />
      <DiagramCallout detail="Choose one exposure method or keep both paths on the same network type." height={58} title="BROKEN: conflicting source routing" tone="danger" width={720} x={60} y={326} />
    </ExplainerDiagram>
  );
}

export function ExposureDecisionDiagram(): React.JSX.Element {
  return (
    <ExplainerDiagram
      caption="Choose by traffic shape: hostname-based web traffic uses a Gateway Route, direct VM access uses a Floating IP, and arbitrary declared TCP or UDP ports use an EIP-backed LoadBalancer."
      description="The exposure decision starts with the workload and protocol. A web application or API uses an HTTPS Gateway Route with automatic hostname and TLS after Issuer setup. Direct SSH or RDP access to a virtual machine uses a dedicated EIP and Floating IP mapping. A custom TCP, UDP, or gRPC service uses a dedicated EIP and LoadBalancer Service with explicit ports. Multiple Services that intentionally share one external address can use the default gateway EIP with distinct ports where the platform supports that pattern."
      diagramId="exposure-decision-explainer"
      minWidth={900}
      title="Choose a Kube-DC exposure method"
      viewBox="0 0 900 484"
    >
      <DiagramEdge points={[[450, 138], [450, 174], [130, 174], [130, 224]]} />
      <DiagramEdge points={[[450, 138], [450, 174], [345, 174], [345, 224]]} />
      <DiagramEdge points={[[450, 138], [450, 174], [565, 174], [565, 224]]} />
      <DiagramEdge points={[[450, 138], [450, 174], [780, 174], [780, 224]]} />
      <DiagramSectionLabel label="WHAT ARE YOU EXPOSING?" lineTo={872} x={28} y={28} />
      <DiagramNode detail="workload + protocol" height={78} icon={Users} title="Exposure need" tone="accent" width={300} x={300} y={60} />
      <DiagramNode tile detail={['web app / API', 'HTTPS + TLS']} height={106} icon={Route} title="Gateway Route" width={200} x={30} y={224} />
      <DiagramNode tile detail={['VM direct access', 'EIP + FIP']} height={106} icon={ArrowLeftRight} title="Floating IP" width={200} x={245} y={224} />
      <DiagramNode tile detail={['TCP / UDP', 'EIP + LB']} height={106} icon={Route} title="LoadBalancer" width={210} x={460} y={224} />
      <DiagramNode tile icon={Route} detail={['multiple Services', 'shared EIP · ports']} height={106} title="Shared gateway" width={200} x={690} y={224} />
      <DiagramCallout detail="Do not combine public-FIP and cloud-LoadBalancer return paths on one endpoint." height={64} title="Keep network type and return path consistent" tone="warning" width={720} x={90} y={370} />
    </ExplainerDiagram>
  );
}

export function OrganizationGroupLifecycleDiagram(): React.JSX.Element {
  return (
    <ExplainerDiagram
      caption="The OrganizationGroup controller keeps the Organization-realm group and all selected Project RoleBindings aligned across create, update, and delete reconciliation."
      description="Creating an OrganizationGroup creates a Keycloak group in the Organization realm and RoleBindings for every Project and role in spec.permissions; new tokens that carry the group claim receive that Project access. Updating the resource reconciles RoleBindings across affected Project backing namespaces. Deleting the resource removes the Keycloak group and all associated RoleBindings."
      diagramId="organization-group-lifecycle-explainer"
      minWidth={840}
      title="OrganizationGroup controller lifecycle"
      viewBox="0 0 840 614"
    >
      <DiagramEdge d="M210 173 H315" kind="control" />
      <DiagramEdge d="M525 150 H630" />
      <DiagramEdge d="M525 196 H630" />
      <DiagramEdge d="M210 318 H315" kind="control" />
      <DiagramEdge d="M525 318 H630" />
      <DiagramEdge d="M210 472 H315" kind="control" />
      <DiagramEdge d="M525 440 H630" />
      <DiagramEdge d="M525 504 H630" />
      <DiagramSectionLabel label="CREATE · UPDATE · DELETE RECONCILIATION" lineTo={812} x={28} y={28} />
      <DiagramNode tile icon={Plus} detail="OrganizationGroup" height={88} title="Create" tone="source" width={180} x={30} y={129} />
      <DiagramNode tile detail="controller" height={88} icon={Settings2} title="Reconcile" tone="accent" width={210} x={315} y={129} />
      <DiagramNode tile icon={Plus} detail={['Keycloak group', 'Project bindings']} height={108} title="Create outputs" width={180} x={630} y={119} />
      <DiagramNode tile icon={RefreshCw} detail={['permissions', 'changed']} height={106} title="Update" tone="source" width={180} x={30} y={265} />
      <DiagramNode tile detail="controller" height={106} icon={Settings2} title="Reconcile" tone="accent" width={210} x={315} y={265} />
      <DiagramNode tile icon={RefreshCw} detail={['affected', 'RoleBindings']} height={106} title="Update outputs" width={180} x={630} y={265} />
      <DiagramNode tile icon={CircleX} detail="OrganizationGroup" height={106} title="Delete" tone="source" width={180} x={30} y={419} />
      <DiagramNode tile detail={['final', 'reconciliation']} height={106} icon={Settings2} title="Reconcile" tone="accent" width={210} x={315} y={419} />
      <DiagramNode tile icon={CircleX} detail={['delete Keycloak', 'delete bindings']} height={126} title="Delete outputs" width={180} x={630} y={409} />
    </ExplainerDiagram>
  );
}
