import KeycloakIcon from '../../../../docs/diagrams/icons/keycloak.svg';
import {BlockStorage, Bucket, ManagedCluster, VirtualMachine} from '../Workspace/product';
import {AppWindow, ArchiveRestore, ArrowLeftRight, Building2, CircleCheck, CircleX, Cloud, CreditCard, Database, FileText, Fingerprint, Gauge, Globe, KeyRound, Network, Package, Plus, Route, Search, Settings2, ShieldCheck, Users, Webhook} from 'lucide-react';
import {
  DiagramBoundary,
  DiagramCallout,
  DiagramEdge,
  DiagramNode,
  DiagramSectionLabel,
  ExplainerDiagram,
} from './index';

export function BillingPlanControllerDiagram(): React.JSX.Element {
  return (
    <ExplainerDiagram
      caption="One Organization reconciliation fans the selected billing plan into compute, default-limit, external-IP, and object-storage enforcement mechanisms."
      description="The billing-plans ConfigMap in the kube-dc namespace is watched by the Organization controller. For each assigned Organization, the controller creates or updates a HierarchicalResourceQuota enforced across child Project backing namespaces, a LimitRange propagated by HNC, EIP quota status checked during EIP creation, and a CephObjectStoreUser whose S3 quota is enforced by Ceph RGW."
      diagramId="billing-plan-controller-explainer"
      minWidth={900}
      title="Billing plan quota reconciliation"
      viewBox="0 0 900 600"
    >
      <DiagramEdge d="M270 116 H330" kind="control" />
      <DiagramEdge d="M570 116 H630" kind="control" />
      <DiagramEdge points={[[750, 160], [750, 196], [130, 196], [130, 246]]} />
      <DiagramEdge points={[[750, 160], [750, 196], [345, 196], [345, 246]]} />
      <DiagramEdge points={[[750, 160], [750, 196], [560, 196], [560, 246]]} />
      <DiagramEdge d="M750 160 V246" />
      <DiagramEdge points={[[130, 352], [130, 390], [345, 390], [345, 430]]} kind="control" />
      <DiagramEdge d="M345 352 V430" kind="control" />
      <DiagramEdge points={[[750, 352], [750, 390], [730, 390], [730, 430]]} kind="data" />
      <DiagramSectionLabel label="PLAN DEFINITION AND ORGANIZATION RECONCILIATION" lineTo={872} x={28} y={28} />
      <DiagramNode tile icon={FileText} detail="kube-dc namespace" height={88} title="billing-plans ConfigMap" tone="source" width={240} x={30} y={72} />
      <DiagramNode tile detail="watches changes" height={88} icon={Settings2} title="Org controller" tone="accent" width={240} x={330} y={72} />
      <DiagramNode tile icon={Building2} detail="assigned plan + addons" height={88} title="Organization" width={240} x={630} y={72} />
      <DiagramNode tile icon={Gauge} detail="compute + memory" height={106} title="HRQ" width={190} x={35} y={246} />
      <DiagramNode tile icon={Gauge} detail={['default requests', 'and limits']} height={106} title="LimitRange" width={190} x={250} y={246} />
      <DiagramNode tile detail={['create-time', 'check']} height={106} icon={ArrowLeftRight} title="EIP quota" width={190} x={465} y={246} />
      <DiagramNode tile icon={Users} detail="rook-ceph" height={106} title="Ceph S3 user" width={190} x={680} y={246} />
      <DiagramNode detail={['all child Project', 'backing namespaces']} height={82} icon={ManagedCluster} title="Project enforcement" width={280} x={205} y={430} />
      <DiagramNode detail="RGW server-side quota" height={82} icon={Bucket} title="S3 enforcement" tone="storage" width={280} x={590} y={430} />
    </ExplainerDiagram>
  );
}

export function SubscriptionLifecycleDiagram(): React.JSX.Element {
  return (
    <ExplainerDiagram
      caption="Cancellation at period end preserves service until deletion, while immediate deletion enters a suspended grace state; suspended and canceled Organizations can both re-subscribe."
      description="A completed checkout activates an Organization subscription. Cancel-at-period-end changes active to canceling, and subscription deletion at the end of the period changes canceling to canceled. A payment failure or manual immediate cancellation sends active to suspended. After a seven-day grace period, suspended becomes canceled. Re-subscription returns either suspended or canceled to active."
      diagramId="subscription-lifecycle-explainer"
      minWidth={840}
      title="Organization subscription lifecycle"
      viewBox="0 0 840 516"
    >
      <DiagramEdge d="M260 128 H330" label="checkout completed" labelWidth={138} labelX={295} labelY={72} />
      <DiagramEdge d="M510 128 H580" label="cancel at period end" labelWidth={150} labelX={545} labelY={72} />
      <DiagramEdge points={[[420, 172], [420, 204], [210, 204], [210, 244]]} label="subscription.deleted" labelWidth={146} labelX={315} labelY={190} />
      <DiagramEdge points={[[670, 172], [670, 204], [630, 204], [630, 244]]} label="period ends" labelWidth={88} labelX={733} labelY={211} />
      <DiagramEdge d="M300 286 H540" label="7-day grace" labelWidth={100} labelX={420} labelY={262} />
      <DiagramEdge points={[[210, 326], [210, 366], [420, 366], [420, 406]]} label="re-subscribe" labelWidth={104} labelX={315} labelY={351} />
      <DiagramEdge points={[[630, 326], [630, 366], [420, 366], [420, 406]]} label="re-subscribe" labelWidth={104} labelX={525} labelY={351} />
      <DiagramSectionLabel label="BILLING WEBHOOK STATE TRANSITIONS" lineTo={812} x={28} y={28} />
      <DiagramNode tile icon={Search} detail="event" height={88} title="Checkout" tone="external" width={200} x={60} y={84} />
      <DiagramNode tile icon={CircleCheck} detail="full plan" height={88} title="Active" tone="accent" width={180} x={330} y={84} />
      <DiagramNode tile icon={CircleX} detail="service continues" height={88} title="Canceling" width={180} x={580} y={84} />
      <DiagramNode icon={Gauge} detail="grace · restricted" height={82} title="Suspended" width={180} x={120} y={244} />
      <DiagramNode icon={CircleX} detail="scaled / blocked" height={82} title="Canceled" width={180} x={540} y={244} />
      <DiagramNode icon={CircleCheck} detail="new subscription" height={72} title="Active again" tone="accent" width={240} x={300} y={406} />
    </ExplainerDiagram>
  );
}

export function Metal3TopologyDiagram(): React.JSX.Element {
  return (
    <ExplainerDiagram
      caption="Three existing RKE2 servers host the management control plane; Metal3 controllers use BMC and provisioning networks to inspect, provision, join, and remediate the separate bare-metal worker pool."
      description="The Kube-DC management cluster has three RKE2 control-plane servers with OVN database replicas. Metal3 control-plane components include Bare Metal Operator managing BareMetalHost resources, Ironic providing PXE or virtual-media provisioning, CAPM3, and Metal3 IPAM. These components reach server BMCs using IPMI, Redfish, iDRAC, or iLO and provision a pool of RKE2 worker nodes that can run KubeVirt. Management, optional provider, provisioning, and BMC networks remain distinct."
      diagramId="metal3-topology-explainer"
      minWidth={900}
      textScale={1.04}
      title="Metal3 bare-metal worker topology"
      viewBox="0 0 900 766"
    >
      <DiagramEdge d="M450 168 V190" />
      <DiagramEdge points={[[450, 266], [450, 294], [250, 294], [250, 334]]} kind="control" />
      <DiagramEdge points={[[450, 266], [450, 294], [650, 294], [650, 334]]} kind="control" />
      <DiagramEdge points={[[250, 416], [250, 444], [390, 444], [390, 484]]} kind="control" />
      <DiagramEdge points={[[650, 416], [650, 444], [510, 444], [510, 484]]} kind="control" />
      <DiagramEdge d="M450 566 V642" />
      <DiagramBoundary height={550} label="KUBE-DC MANAGEMENT CLUSTER" labelWidth={310} width={860} x={20} y={30} />
      <DiagramNode detail={['master-1 · master-2', 'master-3 · RKE2 + OVN DB']} height={88} icon={CreditCard} title="Control-plane servers" width={360} x={270} y={80} />
      <DiagramNode detail="Cluster API Provider Metal3 + IPAM" height={76} icon={Settings2} title="CAPM3 control" tone="accent" width={420} x={240} y={190} />
      <DiagramNode detail={['BareMetalHost CRs', 'power + inspection']} height={82} icon={Settings2} title="Bare Metal Operator" width={300} x={100} y={334} />
      <DiagramNode detail={['PXE / virtual media', 'image provisioning']} height={82} icon={Cloud} title="Ironic" width={300} x={500} y={334} />
      <DiagramNode detail={['IPMI · Redfish', 'iDRAC · iLO']} height={82} icon={Network} title="BMC path" tone="external" width={300} x={300} y={484} />
      <DiagramBoundary height={150} kind="network" label="BARE-METAL WORKER POOL" labelWidth={270} width={860} x={20} y={596} />
      <DiagramNode detail={['worker-1 · worker-2 · worker-3 · worker-N', 'RKE2 agents · KubeVirt eligible']} height={82} icon={Plus} title="Provisioned workers" width={700} x={100} y={642} />
    </ExplainerDiagram>
  );
}

export function MetalLbHaDiagram(): React.JSX.Element {
  return (
    <ExplainerDiagram
      caption="All control-plane nodes run a speaker, but one elected speaker announces the service IP at a time; traffic arriving on that node is forwarded through Kubernetes service routing to Envoy."
      description="Internet traffic targets one floating public IP. MetalLB speakers run on all three control-plane nodes, and one speaker wins the leader election for that address and announces it on the public layer-two network using ARP. Traffic lands on the announcing node, kube-proxy forwards the LoadBalancer Service, and the request reaches an Envoy Gateway Pod. If that node fails, another speaker announces the address."
      diagramId="metallb-ha-explainer"
      minWidth={840}
      title="MetalLB layer-two failover for Envoy Gateway"
      viewBox="0 0 840 546"
    >
      <DiagramEdge d="M420 116 V160" />
      <DiagramEdge d="M420 242 V320" kind="control" />
      <DiagramEdge d="M420 398 V442" />
      <DiagramSectionLabel label="PUBLIC LOADBALANCER PATH" lineTo={812} x={28} y={28} />
      <DiagramNode detail="external clients" height={68} icon={Globe} title="Internet" tone="external" width={260} x={290} y={48} />
      <DiagramNode detail="X.X.X.X" height={82} icon={ArrowLeftRight} title="Floating service IP" tone="accent" width={300} x={270} y={160} />
      <DiagramBoundary height={142} kind="network" label="METALLB SPEAKERS" labelWidth={172} width={700} x={70} y={266} />
      <DiagramNode icon={CreditCard} detail={['master-0 · master-1 · master-2', 'L2 ARP on public interface']} height={78} title="Control-plane nodes" width={580} x={130} y={320} />
      <DiagramNode detail={['kube-proxy Service path', 'automatic speaker failover']} height={82} icon={Route} title="Envoy Gateway Pod" width={340} x={250} y={442} />
    </ExplainerDiagram>
  );
}

export function EtcdEncryptionDiagram(): React.JSX.Element {
  return (
    <ExplainerDiagram
      caption="The apiserver encrypts Kubernetes objects locally and sends only envelope-key operations over the KMS v2 UDS to the sidecar; etcd receives encrypted rows and OpenBao wraps keys over HTTPS."
      description="Inside each Kamaji TenantControlPlane Pod, kube-apiserver uses its EncryptionConfiguration to call the kube-dc KMS plugin sidecar over a Unix Domain Socket using Kubernetes KMS v2. The apiserver writes and reads encrypted object data from its Kamaji-managed etcd StatefulSet. The plugin authenticates to the Organization OpenBao namespace and uses the Transit engine over HTTPS to encrypt and decrypt data-encryption keys under the selected key-encryption key."
      diagramId="etcd-encryption-explainer"
      minWidth={840}
      title="Managed Cluster etcd encryption architecture"
      viewBox="0 0 840 500"
    >
      <DiagramEdge bidirectional d="M360 180 H480" kind="control" label="KMS v2 · UDS" labelWidth={104} labelX={420} labelY={154} />
      <DiagramEdge bidirectional d="M230 222 V330" kind="data" label="encrypted rows" labelWidth={112} labelX={302} labelY={280} />
      <DiagramEdge bidirectional d="M610 222 V330" kind="control" label="HTTPS Transit" labelWidth={108} labelX={683} labelY={280} />
      <DiagramBoundary height={400} label="KAMAJI TENANTCONTROLPLANE POD" labelWidth={320} width={800} x={20} y={50} />
      <DiagramNode detail="EncryptionConfiguration" height={92} icon={Webhook} title="kube-apiserver" tone="accent" width={300} x={60} y={130} />
      <DiagramNode detail={['native sidecar', 'KMS v2 gRPC server']} height={92} icon={KeyRound} title="kms-plugin" width={300} x={480} y={130} />
      <DiagramNode detail={['per-cluster StatefulSet', 'ciphertext at rest']} height={92} icon={Database} title="Kamaji etcd" tone="storage" width={300} x={80} y={330} />
      <DiagramNode detail={['Organization namespace', 'Transit key / KEK']} height={92} icon={ShieldCheck} title="OpenBao" width={300} x={460} y={330} />
    </ExplainerDiagram>
  );
}

export function ExternalNetworksDiagram(): React.JSX.Element {
  return (
    <ExplainerDiagram
      caption="The sample uses one bonded carrier with two tagged provider segments; VLAN IDs, CIDRs, and the bond name are installation examples rather than universal requirements."
      description="A physical bonded interface named bond0 carries two example external network segments. VLAN 200 provides the ext-cloud ProviderNetwork and subnet 100.65.0.0/16. VLAN 300 provides the ext-public ProviderNetwork and subnet 192.0.2.0/28. Eligible nodes attach the configured segments to OVS; untagged and other physical layouts are also supported when configured explicitly."
      diagramId="external-networks-explainer"
      minWidth={840}
      title="Cloud and public external network example"
      viewBox="0 0 840 390"
    >
      <DiagramEdge points={[[420, 142], [420, 178], [210, 178], [210, 218]]} kind="data" />
      <DiagramEdge points={[[420, 142], [420, 178], [630, 178], [630, 218]]} kind="data" />
      <DiagramSectionLabel label="EXAMPLE NODE PROVIDER ATTACHMENT" lineTo={812} x={28} y={28} />
      <DiagramNode detail="bond0 · carrier" height={82} icon={Cloud} title="Physical interface" tone="external" width={300} x={270} y={60} />
      <DiagramNode detail={['VLAN 200', '100.65.0.0/16 · ext-cloud']} height={92} icon={Cloud} title="Cloud network" width={340} x={40} y={218} />
      <DiagramNode detail={['VLAN 300', '192.0.2.0/28 · ext-public']} height={92} icon={Globe} title="Public network" width={340} x={460} y={218} />
    </ExplainerDiagram>
  );
}

export function ImageCatalogDiagram(): React.JSX.Element {
  return (
    <ExplainerDiagram
      caption="Chart configuration drives one scheduled mirror; verified image objects and manifests in Rook are summarized into the catalog ConfigMap consumed by the backend and VM-creation UI."
      description="Per-family osImages.catalog and discovery values render the images-configmap. The weekly cdi-os-mirror-refresh CronJob reads that configuration, downloads and verifies upstream images, and uploads versioned QCOW2 objects, manifests, latest aliases, and pointers to the cdi-os-images bucket in Rook RGW. After a successful run it publishes schema-v2 cdi-os-catalog data in the kube-dc namespace. kube-dc-backend reads that catalog and serves the create-VM user interface with fallback behavior documented on the page."
      diagramId="image-catalog-explainer"
      minWidth={900}
      title="Kube-DC operating-system image catalog"
      viewBox="0 0 900 680"
    >
      <DiagramEdge d="M250 116 H325" kind="control" />
      <DiagramEdge d="M575 116 H650" kind="control" />
      <DiagramEdge points={[[760, 157], [760, 190], [675, 190], [675, 230]]} kind="data" />
      <DiagramEdge points={[[675, 322], [675, 356], [450, 356], [450, 390]]} kind="control" />
      <DiagramEdge d="M450 472 V520" />
      <DiagramEdge d="M450 592 V610" />
      <DiagramSectionLabel label="CONFIGURE · MIRROR · PUBLISH · CONSUME" lineTo={872} x={28} y={28} />
      <DiagramNode detail="osImages.catalog" height={72} icon={FileText} title="Chart values" tone="source" width={220} x={30} y={80} />
      <DiagramNode icon={FileText} detail="per-family inputs" height={72} title="images-configmap" width={250} x={325} y={80} />
      <DiagramNode detail={['weekly refresh', 'download + verify']} height={82} icon={ArchiveRestore} title="Mirror CronJob" tone="accent" width={220} x={650} y={75} />
      <DiagramNode detail={['versioned QCOW2 + manifests', 'latest aliases + pointers']} height={92} icon={Bucket} title="Rook image bucket" tone="storage" width={350} x={500} y={230} />
      <DiagramNode icon={FileText} detail={['schema v2 · multi-version', 'kube-dc namespace']} height={82} title="cdi-os-catalog" width={300} x={300} y={390} />
      <DiagramNode detail="create-VM image API" height={72} icon={Settings2} title="kube-dc-backend" width={300} x={300} y={520} />
      <DiagramCallout detail="Catalog versions appear in the UI; mirror status stays operational." height={58} title="VM creation UI" width={620} x={140} y={610} />
    </ExplainerDiagram>
  );
}

export function OsImageOperationsDiagram(): React.JSX.Element {
  return (
    <ExplainerDiagram
      caption="Linux starts with an installed cloud image. Windows starts with an installer ISO. Both paths produce a snapshot that operators test before making it available to Projects."
      description="CDI imports a pinned Linux image into a Block volume. A Windows build runs Setup and Sysprep, verifies the seal, then exports a qcow2 disk for import. Operators test a snapshot clone, promote the golden image and publish it to Projects for VM root disks."
      diagramId="os-image-operations-explainer"
      title="From OS images to Project VM disks"
      viewBox="0 0 900 604"
    >
      <DiagramEdge d="M202 112 H266" />
      <DiagramEdge d="M202 244 H266" />
      <DiagramEdge d="M438 112 H502" />
      <DiagramEdge d="M438 244 H502" />
      <DiagramEdge d="M674 244 H706" />
      <DiagramEdge points={[[674, 112], [876, 112], [876, 412], [574, 412]]} kind="data" />
      <DiagramEdge points={[[782, 288], [782, 332], [450, 332], [450, 372]]} kind="data" />
      <DiagramEdge points={[[326, 412], [118, 412], [118, 500]]} />
      <DiagramEdge d="M574 542 H646" />
      <DiagramEdge d="M214 542 H326" kind="control" label="approve" labelWidth={72} labelX={270} labelY={527} />
      <DiagramSectionLabel label="PREPARE THE SOURCE DISKS" lineTo={878} x={22} y={28} />
      <DiagramNode tile x={22} y={68} width={180} height={88} title="Linux" detail="Cloud image" icon={Cloud} tone="external" />
      <DiagramNode tile icon={Settings2} x={266} y={68} width={172} height={88} title="CDI import" detail="Pinned image" />
      <DiagramNode tile icon={BlockStorage} x={502} y={68} width={172} height={88} title="Block volume" detail="Shared VM disk" />
      <DiagramNode tile x={22} y={200} width={180} height={88} title="Windows" detail="Installer ISO" icon={VirtualMachine} tone="external" />
      <DiagramNode tile icon={VirtualMachine} x={266} y={200} width={172} height={88} title="Build VM" detail="Setup and Sysprep" />
      <DiagramNode tile icon={CircleCheck} x={502} y={200} width={172} height={88} title="Verify seal" detail="Export qcow2" />
      <DiagramNode tile icon={Settings2} x={706} y={200} width={152} height={88} title="CDI import" detail="Image bucket" />
      <DiagramNode x={326} y={372} width={248} height={80} title="Ready snapshot" detail="VolumeSnapshot" icon={CircleCheck} tone="accent" />
      <DiagramNode x={22} y={500} width={192} height={84} title="Validation" detail="Test a clone" icon={ShieldCheck} />
      <DiagramNode x={326} y={500} width={248} height={84} title="Promote image" detail="GoldenImageSelection" icon={Package} tone="accent" />
      <DiagramNode x={646} y={500} width={238} height={84} title="Project snapshot" detail="Clone to VM root disk" icon={ArchiveRestore} tone="source" />
    </ExplainerDiagram>
  );
}

export function SsoArchitectureDiagram(): React.JSX.Element {
  return (
    <ExplainerDiagram
      caption="The shared sso realm owns the one Google integration and broker client; Organization realms remain the token issuers and preserve Organization-specific sessions and permissions."
      description="A central Keycloak realm named sso contains the Google identity provider with email auto-linking, the kube-dc console client, the sso-broker client, passwordless registration with email verification, and Organization membership groups under /orgs. Organization-specific realms such as shalb, acme, and foo configure the sso realm as an OIDC identity provider. Authentication is brokered through sso, but tokens for Organization access are issued by the selected Organization realm."
      diagramId="sso-architecture-explainer"
      minWidth={900}
      title="Central Google SSO with Organization realms"
      viewBox="0 0 900 580"
    >
      <DiagramEdge d="M240 150 H300" />
      <DiagramEdge d="M600 150 H660" kind="control" />
      <DiagramEdge points={[[450, 196], [450, 298], [155, 298], [155, 338]]} kind="control" />
      <DiagramEdge d="M450 196 V338" kind="control" />
      <DiagramEdge points={[[450, 196], [450, 298], [745, 298], [745, 338]]} kind="control" />
      <DiagramBoundary height={245} label="KEYCLOAK REALM · SSO" labelWidth={230} width={860} x={20} y={40} />
      <DiagramNode detail={['OAuth', 'auto-link']} height={82} icon={Users} title="Google IdP" tone="external" width={200} x={40} y={109} />
      <DiagramNode detail={['console client', 'broker client · groups']} height={92} icon={KeycloakIcon} title="Central sso realm" tone="accent" width={300} x={300} y={104} />
      <DiagramNode icon={Fingerprint} detail="email verification" height={82} title="Registration" width={200} x={660} y={109} />
      <DiagramSectionLabel label="OIDC" lineTo={125} x={28} y={310} />
      <DiagramNode detail={['local users', 'SSO IdP']} height={82} icon={Fingerprint} title="Realm: shalb" width={250} x={30} y={338} />
      <DiagramNode detail={['local users', 'SSO IdP']} height={82} icon={Fingerprint} title="Realm: acme" width={250} x={325} y={338} />
      <DiagramNode detail={['local users', 'SSO IdP']} height={82} icon={Fingerprint} title="Realm: foo" width={250} x={620} y={338} />
      <DiagramCallout detail="The selected Organization realm issues the console and Kubernetes token." height={64} title="Organization isolation remains" width={660} x={120} y={480} />
    </ExplainerDiagram>
  );
}

export function SsoUserJourneyDiagram(): React.JSX.Element {
  return (
    <ExplainerDiagram
      caption="Registration and login are distinct paths: registration verifies identity before Organization selection, while Google login brokers an existing identity into the selected Organization realm and console session."
      description="For self-service registration, a user enters email and name without a password, verifies the email, chooses to create or join an Organization, sets a password only when creating an Organization, and is redirected to the console. For Google SSO login, the user starts from the Organization console, authenticates with Google, the central sso realm auto-links by email, the identity is brokered to the Organization realm, that realm issues the token, and the user returns to the console."
      diagramId="sso-user-journey-explainer"
      minWidth={900}
      textScale={1.04}
      title="Self-service registration and Google SSO login"
      viewBox="0 0 900 706"
    >
      <DiagramEdge d="M190 180 H215" />
      <DiagramEdge d="M385 180 H410" />
      <DiagramEdge d="M590 180 H615" />
      <DiagramEdge points={[[785, 180], [820, 180], [820, 284], [700, 284], [700, 296]]} />
      <DiagramEdge d="M190 488 H215" />
      <DiagramEdge d="M385 488 H410" />
      <DiagramEdge d="M590 488 H615" />
      <DiagramEdge points={[[785, 488], [820, 488], [820, 592], [700, 592], [700, 604]]} />
      <DiagramSectionLabel label="SELF-SERVICE REGISTRATION" lineTo={872} x={28} y={28} />
      <DiagramNode tile detail={['email', 'name']} height={110} icon={Fingerprint} title="Sign up" width={160} x={30} y={125} />
      <DiagramNode tile icon={CircleCheck} detail="email link" height={110} title="Verify" width={170} x={215} y={125} />
      <DiagramNode tile icon={Building2} detail="create or join" height={110} title="Organization" width={180} x={410} y={125} />
      <DiagramNode tile icon={CircleCheck} detail={['only on create', 'set password']} height={110} title="Complete profile" width={170} x={615} y={125} />
      <DiagramNode detail="Organization ready" height={72} icon={AppWindow} title="Console" tone="accent" width={260} x={570} y={296} />
      <DiagramSectionLabel label="GOOGLE SSO LOGIN" lineTo={872} x={28} y={378} />
      <DiagramNode tile detail={['Org', 'login']} height={110} icon={AppWindow} title="Console" width={160} x={30} y={433} />
      <DiagramNode tile detail="OAuth" height={110} icon={Users} title="Google" tone="external" width={170} x={215} y={433} />
      <DiagramNode tile detail={['email', 'auto-link']} height={110} icon={KeycloakIcon} title="sso realm" width={180} x={410} y={433} />
      <DiagramNode tile detail={['broker', 'token']} height={110} icon={KeycloakIcon} title="Org realm" width={170} x={615} y={433} />
      <DiagramNode detail="authenticated session" height={72} icon={AppWindow} title="Console" tone="accent" width={260} x={570} y={604} />
    </ExplainerDiagram>
  );
}
