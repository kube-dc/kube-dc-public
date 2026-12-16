import {ManagedCluster, ServiceGrid} from '../Workspace/product';
import {Cloud, Container, GitBranch, Network, Server, Settings2} from 'lucide-react';
import {
  DiagramBoundary,
  DiagramEdge,
  DiagramNode,
  DiagramSectionLabel,
  ExplainerDiagram,
} from './index';

export default function ReferenceArchitectureDiagram(): React.JSX.Element {
  return (
    <ExplainerDiagram
      caption="Illustrative production topology only. Actual node count, worker capacity, network attachment, and service placement depend on the enabled platform capabilities and workload profile."
      description="An illustrative Kubernetes management cluster contains three RKE2 server nodes forming the control-plane and etcd quorum, a management network, a separate RKE2 worker pool, and Kube-DC platform services. Operators manage the server pool while Fleet and Flux continuously reconcile platform services. Optional provider networks attach to the platform, which programs one VPC and workload subnet per Project and provisions Managed Cluster control planes with separate Kubernetes APIs, authorization, and CNI boundaries."
      diagramId="reference-architecture-explainer"
      minWidth={840}
      title="Illustrative Kube-DC reference architecture"
      viewBox="0 0 840 970"
    >
      <DiagramEdge d="M210 87 H220" kind="control" />
      <DiagramEdge points={[[210, 207], [225, 207], [225, 650], [350, 650]]} kind="asynchronous" />

      <DiagramEdge d="M345 223 V256" directed={false} kind="data" />
      <DiagramEdge d="M520 223 V256" directed={false} kind="data" />
      <DiagramEdge d="M695 223 V256" directed={false} kind="data" />
      <DiagramEdge d="M345 256 H695" directed={false} kind="data" />
      <DiagramEdge d="M520 256 V301" kind="data" />

      <DiagramEdge points={[[520, 379], [520, 435], [345, 435], [345, 457]]} kind="data" />
      <DiagramEdge d="M520 379 V457" kind="data" />
      <DiagramEdge points={[[520, 379], [520, 435], [695, 435], [695, 457]]} kind="data" />
      <DiagramEdge d="M520 545 V628" kind="control" />

      <DiagramEdge bidirectional points={[[210, 830], [272, 830], [272, 682], [350, 682]]} kind="data" />
      <DiagramEdge points={[[520, 706], [520, 736.5], [420, 736.5], [420, 779]]} kind="asynchronous" />
      <DiagramEdge points={[[520, 706], [520, 736.5], [680, 736.5], [680, 779]]} kind="asynchronous" />
      <DiagramEdge d="M560 823.9 H580" kind="control" />
      <DiagramEdge d="M420 857 V882" />

      <DiagramSectionLabel label="OPERATIONS AND DESIRED STATE" lineTo={812} x={28} y={28} />
      <DiagramBoundary
        height={694}
        label="KUBERNETES MANAGEMENT CLUSTER · PRODUCTION EXAMPLE"
        labelWidth={550}
        width={600}
        x={220}
        y={48}
      />
      <DiagramBoundary
        height={188}
        label="RKE2 SERVER POOL · CONTROL PLANE AND ETCD QUORUM"
        labelWidth={450}
        width={540}
        x={250}
        y={82}
      />
      <DiagramBoundary
        height={199}
        label="WORKER POOL"
        labelWidth={123}
        width={540}
        x={250}
        y={389}
      />
      <DiagramSectionLabel label="BOUNDARIES" lineTo={159} x={28} y={759} />

      <DiagramNode detail="automation" height={74} icon={Settings2} title="Operators" tone="external" width={190} x={20} y={50} />
      <DiagramNode detail={["continuous", "reconciliation"]} height={98} icon={GitBranch} title="Fleet + Flux" tone="source" width={190} x={20} y={150} />

      <DiagramNode tile detail="RKE2" height={88} icon={Server} title="Server 1" width={150} x={270} y={135} />
      <DiagramNode tile detail="RKE2" height={88} icon={Server} title="Server 2" width={150} x={445} y={135} />
      <DiagramNode tile detail="RKE2" height={88} icon={Server} title="Server 3" width={150} x={620} y={135} />

      <DiagramNode detail={["node · API · etcd", "SSH traffic"]} height={78} icon={Network} title="Management network" width={340} x={350} y={301} />

      <DiagramNode tile detail="RKE2" height={88} icon={Server} title="Worker 1" width={150} x={270} y={457} />
      <DiagramNode tile detail="RKE2" height={88} icon={Server} title="Worker 2" width={150} x={445} y={457} />
      <DiagramNode tile detail="RKE2" height={88} icon={Server} title="Worker N" tone="muted" width={150} x={620} y={457} />

      <DiagramNode detail={["Kube-DC · Kube-OVN", "KubeVirt · shared services"]} height={78} icon={ServiceGrid} title="Platform services" tone="accent" width={340} x={350} y={628} />

      <DiagramNode detail={["optional", "ext-cloud", "ext-public"]} height={102} icon={Cloud} title="Providers" tone="external" width={190} x={20} y={779} />
      <DiagramNode detail={["one VPC + subnet", "per Project"]} height={78} icon={Network} title="Project networks" width={260} x={300} y={779} />
      <DiagramNode detail={["separate API", "authorization · CNI"]} height={78} icon={ManagedCluster} title="Managed Clusters" width={240} x={580} y={779} />
      <DiagramNode icon={Container} detail={["namespaces · Pods", "VMs · cluster workers"]} height={82} title="Project workloads" width={260} x={300} y={882} />

    </ExplainerDiagram>
  );
}
