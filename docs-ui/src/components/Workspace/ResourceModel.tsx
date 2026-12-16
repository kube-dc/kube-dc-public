import {ServiceGrid, VirtualMachine, ManagedCluster} from './product';
import {useRef, type ComponentType} from 'react';
import {
  AppWindow,
  Building2,
  Folder,
  Maximize2,
  Workflow,
  X,
  Container,
  Layers,
  Network,
  Globe,
  History,
  Cable,
  Route,
  ArrowLeftRight,
  Split,
  Boxes,
  LockKeyhole,
} from 'lucide-react';
import {TileIcon} from './catalog';

type Item = readonly [ComponentType<{size?: number}>, string, string, string?];
interface Model {
  id: string;
  title: string;
  description: string;
  root: Item;
  focus: Item;
  branches: readonly [Item, Item, Item, Item];
}

function Parent({item: [Icon, title, detail], kind}: {item: Item; kind: 'org' | 'proj'}) {
  return (
    <div className={'node ' + kind}>
      <TileIcon icon={Icon} />
      <div>
        <strong>{title}</strong>
        <span>{detail}</span>
      </div>
    </div>
  );
}

function Plot({model}: {model: Model}) {
  return (
    <div className="plot" role="img" aria-label={model.description}>
      <Parent item={model.root} kind="org" />
      <div className="stem" />
      <Parent item={model.focus} kind="proj" />
      <div className="fork">
        <i />
        <i />
        <i />
        <i />
      </div>
      <div className="kids">
        {model.branches.map(([Icon, title, detail, color]) => (
          <div key={title} className={'node kid ' + color}>
            <Icon size={23} />
            <strong>{title}</strong>
            <span>{detail}</span>
          </div>
        ))}
      </div>
    </div>
  );
}
function ModelFigure(model: Model) {
  const zoom = useRef<HTMLDialogElement>(null);
  return (
    <figure className="diagram" data-diagram-explainer="true" data-diagram-id={model.id}>
      <figcaption className="figtitle">
        <Workflow size={17} /> {model.title}
        <button className="tap" onClick={() => zoom.current?.showModal()} aria-label="Expand diagram">
          <Maximize2 size={16} />
        </button>
      </figcaption>
      <Plot model={model} />
      <dialog className="zoom" ref={zoom} aria-label={model.title}>
        <div className="figtitle">
          {model.title}
          <button className="tap" onClick={() => zoom.current?.close()} aria-label="Close diagram">
            <X size={18} />
          </button>
        </div>
        <Plot model={model} />
      </dialog>
    </figure>
  );
}

export function CloudResourceModelDiagram() {
  return (
    <ModelFigure
      id="cloud-resource-model-explainer"
      title="Resource model"
      description="An Organization shares identity, billing, and quota. Each Project has a backing namespace and private network for applications, virtual machines, platform services, and optional Managed Clusters with a separate Kubernetes API."
      root={[Building2, 'Organization', 'Identity, membership, billing and quota']}
      focus={[Folder, 'Project', 'Namespace and private network']}
      branches={[
        [AppWindow, 'Applications', 'Containers', 'blue'],
        [VirtualMachine, 'Virtual machines', 'KubeVirt', 'violet'],
        [ServiceGrid, 'Platform services', 'Network, storage, databases', 'teal'],
        [ManagedCluster, 'Managed Clusters', 'Separate Kubernetes API', 'blue'],
      ]}
    />
  );
}

export function FirstApplicationDiagram() {
  return (
    <ModelFigure
      id="first-application-explainer"
      title="From container image to public web app"
      description="The hello Application runs a web server on port 8080. Kube-DC creates a Deployment and a Service, publishes an HTTPS address, and records the release for rollback."
      root={[Container, 'Container image', 'Web server listening on port 8080']}
      focus={[AppWindow, 'Application', 'hello · public access enabled']}
      branches={[
        [Layers, 'Deployment', 'Runs the web server Pods', 'blue'],
        [Network, 'Service', 'Routes traffic to ready Pods', 'violet'],
        [Globe, 'HTTPS address', 'A URL for your visitors', 'teal'],
        [History, 'Release history', 'Roll back to an earlier version', 'blue'],
      ]}
    />
  );
}

export function AccessOptionsDiagram() {
  return (
    <ModelFigure
      id="access-options-explainer"
      title="Choosing how clients connect"
      description="For private traffic use ClusterIP. For web traffic by hostname use a Gateway route. For specific TCP or UDP ports use a LoadBalancer Service. For a VM with a one-to-one address mapping use a Floating IP."
      root={[Boxes, 'Project workload', 'Application, service, or VM']}
      focus={[Split, 'Connection type', 'Choose by audience and protocol']}
      branches={[
        [LockKeyhole, 'ClusterIP', 'Private service traffic', 'teal'],
        [Route, 'Gateway route', 'Web traffic by hostname', 'blue'],
        [Cable, 'LoadBalancer', 'Selected TCP or UDP ports', 'violet'],
        [ArrowLeftRight, 'Floating IP', 'One-to-one NAT for a VM', 'blue'],
      ]}
    />
  );
}
