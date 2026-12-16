import {ManagedCluster, ServiceGrid, VirtualMachine} from '../Workspace/product';
import {Building2, Container, Folder} from 'lucide-react';
import React from 'react';

import {
  DiagramCallout,
  DiagramEdge,
  DiagramNode,
  ExplainerDiagram,
} from './index';

export default function ProductModelDiagram(): React.JSX.Element {
  return (
    <ExplainerDiagram
      diagramId="product-model-explainer"
      title="Kube-DC product hierarchy"
      description="A management cluster contains the acme and example Organizations. The acme Organization contains production and development Projects. The production Project contains virtual machines, container workloads, managed services and object storage, and a Managed Cluster."
      caption={
        <>
          Acme has two Projects. The production Project runs VMs, containers, data
          services, and a Managed Cluster with its own API.
        </>
      }
      viewBox="0 0 840 620"
      minWidth={840}
    >
      <DiagramEdge points={[[420, 104], [420, 127], [205, 127], [205, 150]]} />
      <DiagramEdge points={[[420, 104], [420, 127], [635, 127], [635, 150]]} />
      <DiagramEdge d="M205 216 V262" />
      <DiagramEdge points={[[205, 216], [205, 239], [635, 239], [635, 262]]} />
      <DiagramEdge d="M205 344 V369" directed={false} />
      <DiagramEdge points={[[205, 369], [126, 369], [126, 394]]} />
      <DiagramEdge points={[[205, 369], [324, 369], [324, 394]]} />
      <DiagramEdge points={[[205, 369], [522, 369], [522, 394]]} />
      <DiagramEdge points={[[205, 369], [720, 369], [720, 394]]} />

      <DiagramNode height={66} icon={ManagedCluster}
        x={300}
        y={38}
        width={240}
        title="Management cluster"
        detail="contains Organizations"
        tone="external"
      />

      <DiagramNode height={66} icon={Building2}
        x={60}
        y={150}
        width={290}
        title="Organization: acme"
        detail="identity · membership · quota"
        tone="external"
      />
      <DiagramNode height={66} icon={Building2}
        x={490}
        y={150}
        width={290}
        title="Organization: example"
        detail="independent tenant boundary"
        tone="muted"
      />

      <DiagramNode icon={Folder}
        x={60}
        y={262}
        width={290}
        height={82}
        title="Project: production"
        detail={['backing namespace', 'dedicated VPC']}
        tone="accent"
      />
      <DiagramNode icon={Folder}
        x={490}
        y={262}
        width={290}
        height={82}
        title="Project: development"
        detail={['backing namespace', 'dedicated VPC']}
      />

      <DiagramNode tile icon={VirtualMachine}
        x={34}
        y={394}
        width={184}
        height={106}
        title="Virtual machines"
        detail="KubeVirt guests"
      />
      <DiagramNode tile icon={Container}
        x={232}
        y={394}
        width={184}
        height={106}
        title="Containers"
        detail="Application Pods"
      />
      <DiagramNode tile icon={ServiceGrid}
        x={430}
        y={394}
        width={184}
        height={106}
        title="Data services"
        detail={['managed services', 'object storage']}
        tone="storage"
      />
      <DiagramNode tile icon={ManagedCluster}
        x={628}
        y={394}
        width={184}
        height={106}
        title="Managed Cluster"
        detail={['separate', 'Kubernetes API']}
      />

      <DiagramCallout
        x={40}
        y={534}
        width={760}
        height={68}
        title="Each Project has its own namespace and private network."
        detail="A Managed Cluster retains its own API, authorization, and CNI boundaries."
      />
    </ExplainerDiagram>
  );
}
