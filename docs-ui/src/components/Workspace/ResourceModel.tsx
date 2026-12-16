import {ServiceGrid, VirtualMachine, ManagedCluster} from './product';
import {useRef} from 'react';
import {AppWindow, Building2, Folder, Maximize2, Workflow, X} from 'lucide-react';
import {TileIcon} from './catalog';

const resources = [
  [AppWindow, 'Applications', 'Containers', 'blue'],
  [VirtualMachine, 'Virtual machines', 'KubeVirt', 'violet'],
  [ServiceGrid, 'Platform services', 'Network, storage, databases', 'teal'],
  [ManagedCluster, 'Managed Clusters', 'Separate Kubernetes API', 'blue'],
] as const;

function Plot() {
  return (
    <div
      className="plot"
      role="img"
      aria-label="An Organization supplies membership, billing and quota. Each Project has a backing namespace and private network for applications, virtual machines, platform services and optional Managed Clusters with a separate Kubernetes API."
    >
      <div className="node org">
        <TileIcon icon={Building2} />
        <div>
          <strong>Organization</strong>
          <span>Identity, membership, billing and quota</span>
        </div>
      </div>
      <div className="stem" />
      <div className="node proj">
        <TileIcon icon={Folder} />
        <div>
          <strong>Project</strong>
          <span>Namespace and private network</span>
        </div>
      </div>
      <div className="fork">
        <i />
        <i />
        <i />
        <i />
      </div>
      <div className="kids">
        {resources.map(([Icon, title, detail, color]) => (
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
export function CloudResourceModelDiagram() {
  const zoom = useRef<HTMLDialogElement>(null);
  return (
    <figure
      className="diagram"
      data-diagram-explainer="true"
      data-diagram-id="cloud-resource-model-explainer"
    >
      <figcaption className="figtitle">
        <Workflow size={17} /> Resource model
        <button
          className="tap"
          onClick={() => zoom.current?.showModal()}
          aria-label="Expand diagram"
        >
          <Maximize2 size={16} />
        </button>
      </figcaption>
      <Plot />
      <dialog className="zoom" ref={zoom} aria-label="Resource model">
        <div className="figtitle">
          Resource model
          <button className="tap" onClick={() => zoom.current?.close()} aria-label="Close diagram">
            <X size={18} />
          </button>
        </div>
        <Plot />
      </dialog>
    </figure>
  );
}
