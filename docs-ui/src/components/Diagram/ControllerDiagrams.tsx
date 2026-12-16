import KeycloakIcon from '../../../../docs/diagrams/icons/keycloak.svg';
import FluxIcon from '../../../../docs/diagrams/icons/flux.svg';
import {BlockStorage, VirtualMachine} from '../Workspace/product';
import {ArrowLeftRight, ChartNoAxesCombined, CircleCheck, Container, FileBadge, FileText, GitBranch, Globe, KeyRound, Link2, Network, Package, Route, Search, Settings2, ShieldCheck, Terminal, Users, Webhook} from 'lucide-react';
import {
  DiagramBoundary,
  DiagramEdge,
  DiagramNode,
  ExplainerDiagram,
} from './index';

export function ControllerTopologyDiagram(): React.JSX.Element {
  return (
    <ExplainerDiagram
      caption="Fleet and Flux deliver desired state to the Kubernetes API; resource-specific Kube-DC controllers then reconcile identity, networking, virtualization, security, endpoints, and observability integrations."
      description="The kube-dc CLI updates the Fleet repository, Flux reconciles it through the Kubernetes API, and Kubernetes resources are watched by Organization and Project, network, security, and platform endpoint controllers. Product controllers integrate with Keycloak, Kube-OVN, KubeVirt, storage, and observability. Network controllers integrate with Kube-OVN. Security controllers integrate with OpenBao, Envoy Gateway, cert-manager, and observability. Endpoint controllers maintain core Kubernetes resources."
      diagramId="controller-topology-explainer"
      minWidth={1000}
      textScale={1.12}
      title="Kube-DC controller topology"
      viewBox="0 0 1000 848"
    >
      <DiagramEdge d="M210 108 H250" kind="control" />
      <DiagramEdge d="M480 108 H530" kind="control" />
      <DiagramEdge d="M730 108 H780" kind="control" />

      <DiagramEdge d="M280 272.2 H370" />
      <DiagramEdge d="M280 411 H370" />
      <DiagramEdge d="M280 549 H370" />
      <DiagramEdge points={[[280, 686.2], [330, 686.2], [330, 411], [370, 411]]} />
      <DiagramEdge d="M280 686.2 H370" />

      <DiagramEdge d="M620 259.8 H700" kind="control" />
      <DiagramEdge points={[[620, 284.2], [660, 284.2], [660, 455], [700, 455]]} kind="control" />
      <DiagramEdge points={[[620, 295], [650, 295], [650, 549], [700, 549]]} kind="control" />
      <DiagramEdge points={[[620, 305], [640, 305], [640, 741], [700, 741]]} kind="control" />
      <DiagramEdge points={[[620, 411], [660, 411], [660, 455], [700, 455]]} kind="control" />
      <DiagramEdge points={[[620, 549], [650, 549], [650, 357], [700, 357]]} kind="control" />
      <DiagramEdge points={[[620, 560.2], [660, 560.2], [660, 643], [700, 643]]} kind="control" />
      <DiagramEdge points={[[620, 571], [640, 571], [640, 741], [700, 741]]} kind="control" />
      <DiagramEdge points={[[370, 686.2], [330, 686.2], [330, 719], [280, 719]]} kind="control" />

      <DiagramNode tile detail={['installation', 'command']} height={114} icon={Terminal} title="kube-dc CLI" tone="external" width={180} x={30} y={51} />
      <DiagramNode tile detail="desired state" height={96} icon={GitBranch} title="Fleet repository" tone="source" width={230} x={250} y={60} />
      <DiagramNode tile detail={['GitOps', 'reconciliation']} height={114} icon={FluxIcon} title="Flux" width={200} x={530} y={51} />
      <DiagramNode tile icon={Webhook} detail="resource API" height={104} title="Kubernetes API" tone="accent" width={190} x={780} y={56} />

      <DiagramBoundary height={636} label="KUBERNETES RESOURCES" labelWidth={230} width={280} x={20} y={182} />
      <DiagramBoundary height={636} label="KUBE-DC MANAGER" labelWidth={205} width={290} x={350} y={182} />
      <DiagramBoundary height={636} label="PLATFORM SYSTEMS" labelWidth={205} width={300} x={680} y={182} />

      <DiagramNode icon={Webhook} detail={['Organization · Project', 'OrganizationGroup']} height={90} title="Product CRDs" width={250} x={30} y={226} />
      <DiagramNode detail="EIp · FIp" height={77.8} icon={Webhook} title="Network CRDs" width={250} x={30} y={372.8} />
      <DiagramNode icon={ShieldCheck} detail={['ManagedSecret · KMSKey', 'ManagedCertificate']} height={92} title="Security CRDs" width={250} x={30} y={503} />
      <DiagramNode icon={Package} detail={['Service · Secret', 'ConfigMap · Namespace']} height={89} title="Core resources" width={250} x={30} y={648.6} />

      <DiagramNode detail={['Organization +', 'Project']} height={90} icon={Settings2} title="Product controllers" tone="accent" width={250} x={370} y={226} />
      <DiagramNode detail={['external IP', 'lifecycle']} height={89} icon={Settings2} title="Network controllers" tone="accent" width={250} x={370} y={367.1} />
      <DiagramNode detail={['secrets +', 'certificates']} height={86} icon={ShieldCheck} title="Security controllers" tone="accent" width={250} x={370} y={506} />
      <DiagramNode detail={['selectorless', 'endpoints']} height={89} icon={Settings2} title="Endpoint controllers" tone="accent" width={250} x={370} y={641.9} />

      <DiagramNode detail="identity" height={70} icon={KeycloakIcon} title="Keycloak" width={270} x={700} y={226} />
      <DiagramNode detail="secret backend" height={66} icon={ShieldCheck} title="OpenBao" width={270} x={700} y={324} />
      <DiagramNode detail="network + Multus" height={66.9} icon={Network} title="Kube-OVN" width={270} x={700} y={421.1} />
      <DiagramNode detail="CDI + storage" height={66} icon={BlockStorage} title="KubeVirt" width={270} x={700} y={516} />
      <DiagramNode detail="Envoy + cert-manager" height={66.1} icon={Route} title="Gateway services" width={270} x={700} y={610} />
      <DiagramNode detail={['Grafana · metrics', 'logs']} height={87.6} icon={ChartNoAxesCombined} title="Observability" width={270} x={700} y={696.4} />
    </ExplainerDiagram>
  );
}

export function ProjectLifecycleDiagram(): React.JSX.Element {
  return (
    <ExplainerDiagram
      caption="Reconciliation proceeds in three operator-visible phases: establish the Organization and identity state, create all Project boundaries and integrations, then materialize group-based Project RoleBindings."
      description="A platform administrator creates an Organization through the Kubernetes API. Product controllers reconcile its Keycloak realm and groups and publish Organization status. An Organization administrator then creates a Project. Product controllers create its backing namespace, hierarchy, RBAC, trust resources, VPC, subnet, network attachment, SNAT, router policies, optional backup and image resources, observability scope, and Project status. Finally, an OrganizationGroup is reconciled into a Keycloak membership target and Project RoleBindings."
      diagramId="project-lifecycle-explainer"
      minWidth={1000}
      textScale={1.12}
      title="Project lifecycle reconciliation"
      viewBox="0 0 1000 1160"
    >
      <DiagramEdge d="M210 152 H250" />
      <DiagramEdge d="M440 152 H470" />
      <DiagramEdge d="M700 152 H750" />
      <DiagramEdge points={[[585, 209], [585, 252], [345, 252], [345, 209]]} kind="control" label="publish status" labelWidth={124} labelX={465} labelY={238} />

      <DiagramEdge d="M210 454 H250" />
      <DiagramEdge d="M440 454 H470" />
      <DiagramEdge points={[[585, 511], [585, 539], [115, 539], [115, 584]]} />
      <DiagramEdge points={[[585, 511], [585, 539], [300, 539], [300, 584]]} />
      <DiagramEdge points={[[585, 511], [585, 539], [485, 539], [485, 584]]} />
      <DiagramEdge points={[[585, 511], [585, 539], [670, 539], [670, 584]]} />
      <DiagramEdge points={[[585, 511], [585, 539], [855, 539], [855, 584]]} kind="control" />

      <DiagramEdge d="M210 868 H250" />
      <DiagramEdge d="M440 868 H470" />
      <DiagramEdge points={[[585, 925], [585, 962], [460, 962], [460, 1003]]} />
      <DiagramEdge points={[[585, 925], [585, 962], [710, 962], [710, 1003]]} kind="control" />

      <DiagramBoundary height={282} label="1 · ORGANIZATION SETUP" labelWidth={230} width={960} x={20} y={30} />
      <DiagramNode tile icon={Users} detail="Create an account" height={114} title="Platform admin" tone="external" width={180} x={30} y={95} />
      <DiagramNode tile icon={Webhook} detail="Organization" height={114} title="Kubernetes API" width={190} x={250} y={95} />
      <DiagramNode tile icon={Settings2} detail={['Reconcile', 'the Organization']} height={114} title="Product controllers" tone="accent" width={230} x={470} y={95} />
      <DiagramNode tile detail="Realm and groups" height={114} icon={KeycloakIcon} title="Keycloak" width={200} x={750} y={95} />

      <DiagramBoundary height={394} label="2 · PROJECT SETUP" labelWidth={190} width={960} x={20} y={332} />
      <DiagramNode tile icon={Users} detail="Create a Project" height={114} title="Org admin" tone="external" width={180} x={30} y={397} />
      <DiagramNode tile icon={Webhook} detail="Project API" height={114} title="Kubernetes API" width={190} x={250} y={397} />
      <DiagramNode tile icon={Settings2} detail='Set up the Project' height={114} title="Product controllers" tone="accent" width={230} x={470} y={397} />
      <DiagramNode tile icon={Webhook} detail={['Namespace, RBAC', 'and trust']} height={114} title="API resources" width={170} x={30} y={584} />
      <DiagramNode tile icon={Route} detail={['VPC, subnet', 'and policies']} height={114} title="Networking" width={170} x={215} y={584} />
      <DiagramNode tile icon={VirtualMachine} detail={['VM images', 'and backups']} height={114} title="Virtualization" width={170} x={400} y={584} />
      <DiagramNode tile icon={ChartNoAxesCombined} detail={['datasource', 'scope']} height={114} title="Observability" width={170} x={585} y={584} />
      <DiagramNode tile icon={CircleCheck} detail={['Project', 'conditions']} height={114} title="Project status" width={170} x={770} y={584} />

      <DiagramBoundary height={395} label="3 · ACCESS MAPPING" labelWidth={205} width={960} x={20} y={746} />
      <DiagramNode tile icon={Users} detail="Create a group" height={114} title="Org admin" tone="external" width={180} x={30} y={811} />
      <DiagramNode tile icon={Webhook} detail={['OrganizationGroup', 'API']} height={114} title="Kubernetes API" width={190} x={250} y={811} />
      <DiagramNode tile icon={Settings2} detail='Apply role mappings' height={114} title="Product controllers" tone="accent" width={230} x={470} y={811} />
      <DiagramNode tile icon={KeycloakIcon} detail={['Sync group', 'membership']} height={114} title="Keycloak" width={220} x={350} y={1003} />
      <DiagramNode tile icon={Link2} detail="Assign Project roles" height={114} title="RoleBindings" width={220} x={600} y={1003} />
    </ExplainerDiagram>
  );
}

export function ControllerNetworkFlowDiagram(): React.JSX.Element {
  return (
    <ExplainerDiagram
      caption="Three paths share the Project VPC but remain distinct: default outbound SNAT, Service LoadBalancer publication, and one-to-one Floating IP translation."
      description="Project virtual machines and Pods connect to the Project VPC and subnet, which uses outbound SNAT to the public or cloud external subnet. A LoadBalancer Service is synchronized by the service load-balancer controller through an EIp allocation and OVN load balancer. A FIp resource is synchronized through an EIp allocation and OVN floating-IP rules. External clients reach the external subnet, which forwards through the appropriate OVN rule to the Service or workload."
      diagramId="controller-network-flow-explainer"
      minWidth={1000}
      textScale={1.23}
      title="Project workload network flow"
      viewBox="0 0 1100 772"
    >
      <DiagramEdge d="M240 218 H300" />
      <DiagramEdge d="M560 218 H630" />
      <DiagramEdge points={[[850, 218], [990, 218], [990, 302]]} />

      <DiagramEdge d="M240 417 H300" />
      <DiagramEdge points={[[560, 417], [590, 417], [590, 570], [630, 570]]} />
      <DiagramEdge d="M740 534 V466" />
      <DiagramEdge d="M990 214 V302" />
      <DiagramEdge points={[[990, 410], [990, 459], [870, 459], [870, 320], [740, 320], [740, 358]]} />
      <DiagramEdge points={[[740, 466], [740, 502], [250, 502], [250, 320], [135, 320], [135, 358]]} />

      <DiagramEdge d="M240 630 H300" />
      <DiagramEdge points={[[560, 630], [590, 630], [590, 590], [630, 590]]} />
      <DiagramEdge d="M740 606 V614" />
      <DiagramEdge points={[[990, 410], [990, 650], [850, 650]]} />
      <DiagramEdge points={[[740, 686], [740, 722], [270, 722], [270, 160], [135, 160], [135, 182]]} />

      <DiagramBoundary height={632} label="PROJECT" labelWidth={105} width={240} x={20} y={110} />
      <DiagramBoundary height={632} label="NETWORK CONTROLLERS" labelWidth={225} width={300} x={280} y={110} />
      <DiagramBoundary height={632} kind="network" label="KUBE-OVN" labelWidth={120} width={260} x={610} y={110} />
      <DiagramBoundary height={632} kind="network" label="EXTERNAL" labelWidth={120} width={210} x={880} y={110} />

      <DiagramNode detail="VMs + Pods" height={72} icon={Container} title="Workloads" width={210} x={30} y={182} />
      <DiagramNode icon={Network} detail="VPC + subnet" height={72} title="Project network" width={260} x={300} y={182} />
      <DiagramNode icon={Route} detail="default egress" height={72} title="Outbound SNAT" width={220} x={630} y={182} />
      <DiagramNode tile icon={Globe} detail="cloud / public" height={108} title="External subnet" width={200} x={890} y={302} />

      <DiagramNode tile icon={Network} detail="type LoadBalancer" height={108} title="Service" width={210} x={30} y={358} />
      <DiagramNode tile detail="Service sync" height={108} icon={Settings2} title="LB controller" width={260} x={300} y={358} />
      <DiagramNode icon={ArrowLeftRight} detail="allocation" height={72} title="EIp" width={220} x={630} y={534} />
      <DiagramNode tile icon={Route} detail="OVN load balancer" height={108} title="Load-balancer rule" width={220} x={630} y={358} />

      <DiagramNode icon={ArrowLeftRight} detail="one-to-one NAT" height={72} title="FIp resource" width={210} x={30} y={594} />
      <DiagramNode detail="Floating IP sync" height={72} icon={Settings2} title="FIp controller" width={260} x={300} y={594} />
      <DiagramNode icon={ArrowLeftRight} detail="DNAT + SNAT" height={72} title="Floating-IP rules" width={220} x={630} y={614} />
      <DiagramNode icon={Users} detail="ingress source" height={72} title="Clients" width={200} x={890} y={142} />
    </ExplainerDiagram>
  );
}

export function ControllerSecurityFlowDiagram(): React.JSX.Element {
  return (
    <ExplainerDiagram
      caption="Security controllers reconcile Project resources. Managed services use their own hub, runner, and binding path for credential rotation."
      description="ManagedSecret, ManagedCertificate, KMSKey, and ServiceCredentialPolicy resources in a Project backing namespace are handled by dedicated security controllers. Secret sync uses OpenBao and writes a projected Kubernetes Secret. Certificate sync uses OpenBao and cert-manager to create a Certificate. KMS key sync uses OpenBao. The managed services hub requests credential rotation through a runner. Bindings receive updated Secrets. The service reports its own status. Other security controllers report to Project status aggregation."
      diagramId="controller-security-flow-explainer"
      minWidth={1000}
      textScale={1.12}
      title="Project secret and certificate flow"
      viewBox="0 0 1000 908"
    >
      <DiagramEdge d="M310 200 H350" />
      <DiagramEdge points={[[630, 200], [665, 200], [665, 182], [700, 182]]} kind="control" />
      <DiagramEdge points={[[390, 236], [390, 253], [335, 253], [335, 693], [100, 693], [100, 708]]} />

      <DiagramEdge d="M310 332 H350" />
      <DiagramEdge points={[[630, 332], [665, 332], [665, 200], [700, 200]]} kind="control" />
      <DiagramEdge d="M630 354 H700" kind="control" />
      <DiagramEdge points={[[930, 390], [930, 422], [975, 422], [975, 788], [240, 788], [240, 808]]} />

      <DiagramEdge d="M310 464 H350" />
      <DiagramEdge points={[[630, 464], [675, 464], [675, 218], [700, 218]]} kind="control" />

      <DiagramEdge d="M310 596 H350" />
      <DiagramEdge d="M630 596 H700" kind="control" />
      <DiagramEdge points={[[490, 639], [490, 684], [170, 684], [170, 708]]} />

      <DiagramEdge points={[[630, 200], [650, 200], [650, 838], [700, 838]]} kind="asynchronous" />
      <DiagramEdge points={[[630, 332], [660, 332], [660, 838], [700, 838]]} kind="asynchronous" />
      <DiagramEdge points={[[630, 464], [670, 464], [670, 838], [700, 838]]} kind="asynchronous" />

      <DiagramBoundary height={808} label="PROJECT BACKING NAMESPACE" labelWidth={285} width={310} x={20} y={70} />
      <DiagramBoundary height={808} label="SECURITY CONTROLLERS" labelWidth={225} width={300} x={340} y={70} />
      <DiagramBoundary height={808} label="PLATFORM BACKENDS" labelWidth={205} width={300} x={680} y={70} />

      <DiagramNode icon={KeyRound} detail="source resource" height={72} title="ManagedSecret" width={280} x={30} y={164} />
      <DiagramNode icon={FileBadge} detail="source resource" height={76} title="ManagedCertificate" width={280} x={30} y={294} />
      <DiagramNode icon={KeyRound} detail="source resource" height={72} title="KMSKey" width={280} x={30} y={428} />
      <DiagramNode icon={KeyRound} detail="source resource" height={76} title="ServiceCredentialPolicy" width={280} x={30} y={558} />
      <DiagramNode icon={KeyRound} detail="managed secret or binding" height={72} title="Projected Secret" width={280} x={30} y={708} />
      <DiagramNode icon={FileBadge} detail="cert-manager output" height={72} title="Certificate" width={280} x={30} y={808} />

      <DiagramNode detail="secret reconciliation" height={72} icon={KeyRound} title="Secret sync" tone="accent" width={280} x={350} y={164} />
      <DiagramNode detail={['certificate', 'reconciliation']} height={86} icon={FileBadge} title="Certificate sync" tone="accent" width={280} x={350} y={289} />
      <DiagramNode detail="key reconciliation" height={72} icon={KeyRound} title="KMS key sync" tone="accent" width={280} x={350} y={428} />
      <DiagramNode detail={['credential', 'reconciliation']} height={86} icon={Network} title="Services hub" tone="accent" width={280} x={350} y={553} />

      <DiagramNode detail="secret + key backend" height={72} icon={ShieldCheck} title="OpenBao" width={270} x={700} y={164} />
      <DiagramNode detail="certificate issuer" height={76} icon={Settings2} title="cert-manager" width={270} x={700} y={314} />
      <DiagramNode detail="credential rotation" height={76} icon={Settings2} title="Service runner" width={270} x={700} y={558} />
      <DiagramNode icon={CircleCheck} detail="controller conditions" height={72} title="Project status" width={270} x={700} y={802} />
    </ExplainerDiagram>
  );
}

export function PlatformEndpointFlowDiagram(): React.JSX.Element {
  return (
    <ExplainerDiagram
      caption="Fleet owns the address pool, listener, and selectorless Service; the endpoint controller probes eligible nodes and maintains its EndpointSlice, while Project clients resolve a stable internal VIP."
      description="The chart and Fleet desired state defines the MetalLB IPAddressPool and advertisement, annotated selectorless LoadBalancer Service, and Envoy or Kubernetes API listener. The Service triggers PlatformEndpointReconciler, which watches the Service and Nodes, probes each eligible node backend, and maintains a companion EndpointSlice attached to the Service. A Managed Cluster or Project workload resolves a vpc-dns hostname rewrite to a stable internal VIP and reaches the same Service."
      diagramId="platform-endpoint-flow-explainer"
      minWidth={1000}
      textScale={1.12}
      title="Platform endpoint reconciliation"
      viewBox="0 0 1000 620"
    >
      <DiagramEdge d="M140 258 V297" kind="control" />
      <DiagramEdge d="M140 421 V383" kind="control" />
      <DiagramEdge points={[[250, 340], [290, 340], [290, 211], [340, 211]]} />
      <DiagramEdge d="M475 258 V302" />
      <DiagramEdge d="M475 378 V426" />
      <DiagramEdge points={[[340, 464], [300, 464], [300, 362], [250, 362]]} kind="control" />
      <DiagramEdge d="M825 258 V302" />
      <DiagramEdge d="M825 378 V426" />
      <DiagramEdge points={[[690, 464], [630, 464], [630, 402], [270, 402], [270, 362], [250, 362]]} />

      <DiagramBoundary height={470} label="FLEET DESIRED STATE" labelWidth={215} width={250} x={20} y={90} />
      <DiagramBoundary height={470} label="ENDPOINT RECONCILER" labelWidth={300} width={300} x={320} y={90} />
      <DiagramBoundary height={470} label="PROJECT VPC PATH" labelWidth={190} width={330} x={650} y={90} />

      <DiagramNode tile icon={ArrowLeftRight} detail="pool + advertisement" height={94} title="MetalLB addresses" tone="source" width={220} x={30} y={164} />
      <DiagramNode icon={Network} detail={['selectorless', 'LoadBalancer']} height={86} title="Annotated Service" tone="source" width={220} x={30} y={297} />
      <DiagramNode icon={Route} detail={['Envoy or', 'Kubernetes API']} height={86} title="Gateway listener" tone="source" width={220} x={30} y={421} />
      <DiagramNode tile detail="Service + Nodes" height={94} icon={Webhook} title="Watch" tone="accent" width={270} x={340} y={164} />
      <DiagramNode icon={Search} detail="eligible node backends" height={76} title="Probe" width={270} x={340} y={302} />
      <DiagramNode icon={FileText} detail="companion resource" height={76} title="EndpointSlice" width={270} x={340} y={426} />
      <DiagramNode tile icon={Users} detail="Managed Cluster / workload" height={94} title="Project client" width={270} x={690} y={164} />
      <DiagramNode detail="hostname rewrite" height={76} icon={Globe} title="vpc-dns" width={270} x={690} y={302} />
      <DiagramNode icon={ArrowLeftRight} detail="stable internal address" height={76} title="Internal VIP" width={270} x={690} y={426} />
    </ExplainerDiagram>
  );
}
