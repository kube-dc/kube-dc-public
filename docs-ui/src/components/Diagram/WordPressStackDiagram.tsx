import {BlockStorage, Bucket} from '../Workspace/product';
import {AppWindow, ArchiveRestore, Database, Network, Route} from 'lucide-react';
import {
  DiagramBoundary,
  DiagramEdge,
  DiagramNode,
  DiagramSectionLabel,
  ExplainerDiagram,
} from './index';

export default function WordPressStackDiagram(): React.JSX.Element {
  return (
    <ExplainerDiagram
      caption="Gateway traffic reaches the WordPress pod through the Service the Application created; the pod mounts the app's data volume and reads managed database credentials. Database and file backups land in separate Project buckets."
      description="A browser sends HTTPS traffic with a certificate to the platform Gateway, which forwards to the wordpress Service in the Project. The Service, created by the wordpress Application, targets one WordPress pod. The pod mounts the app's data volume wordpress-data and reads managed MariaDB credentials. The database writes daily backups to the Project S3 bucket, while a backup Job reads the data volume and archives wp-content to a separate wordpress-files bucket."
      diagramId="wordpress-stack-explainer"
      minWidth={840}
      title="WordPress services in a Kube-DC Project"
      viewBox="0 0 840 690"
    >
      <DiagramEdge d="M190 113 H350" label="HTTPS + certificate" labelWidth={142} labelX={270} labelY={97} />
      <DiagramEdge d="M580 113 H610" />
      <DiagramEdge points={[[710, 166], [710, 185], [420, 185], [420, 238]]} />
      <DiagramEdge d="M420 320 V424" directed={false} kind="data" />
      <DiagramEdge points={[[480, 320], [480, 378], [680, 378], [680, 424]]} label="credentials" labelWidth={92} labelX={600} labelY={361} />
      <DiagramEdge d="M170 477 H310" directed={false} kind="data" label="reads volume" labelWidth={98} labelX={240} labelY={444} />
      <DiagramEdge points={[[680, 530], [680, 572], [565, 572], [565, 608]]} kind="data" label="daily backups" labelWidth={108} labelX={616} labelY={556} />
      <DiagramEdge points={[[100, 530], [100, 572], [285, 572], [285, 608]]} kind="data" label="wp-content archive" labelWidth={134} labelX={202} labelY={556} />

      <DiagramSectionLabel label="PUBLIC REQUEST PATH" lineTo={812} x={28} y={28} />
      <DiagramNode tile detail={['external', 'client']} height={106} icon={AppWindow} title="Browser" tone="external" width={160} x={30} y={60} />
      <DiagramNode tile detail="TLS entry point" height={106} icon={Route} title="Platform Gateway" tone="accent" width={230} x={350} y={60} />
      <DiagramNode tile icon={Network} detail="wordpress" height={106} title="Service" width={200} x={610} y={60} />

      <DiagramBoundary height={381} label="PROJECT RESOURCES" labelWidth={185} width={800} x={20} y={204} />
      <DiagramNode detail="Application wordpress" height={82} icon={AppWindow} title="WordPress pod" width={220} x={310} y={238} />
      <DiagramNode detail="wordpress-data" tile height={106} icon={BlockStorage} title="Data volume" tone="storage" width={220} x={310} y={424} />
      <DiagramNode tile icon={ArchiveRestore} detail={['wp-content', 'backup']} height={106} title="Backup Job" width={140} x={30} y={424} />
      <DiagramNode tile detail="managed credentials" height={106} icon={Database} title="Managed MariaDB" width={230} x={565} y={424} />
      <DiagramNode detail="wordpress-files" height={60} icon={Bucket} title="File bucket" tone="storage" width={230} x={170} y={608} />
      <DiagramNode detail="database backups" height={60} icon={Bucket} title="Project S3 bucket" tone="storage" width={230} x={450} y={608} />
    </ExplainerDiagram>
  );
}
