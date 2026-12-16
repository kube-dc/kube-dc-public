import FluxIcon from '../../../../docs/diagrams/icons/flux.svg';
import {AppWindow, Bell, ChartNoAxesCombined, CircleCheck, GitBranch, KeyRound, Plus, RefreshCw, Search, Settings2} from 'lucide-react';
import {DiagramEdge, DiagramNode, DiagramSectionLabel, ExplainerDiagram} from './index';
import {LinearFlowDiagram} from './FlowDiagram';

export function AlertNotificationArchitecture(): React.JSX.Element {
  return (
    <ExplainerDiagram
      diagramId="alert-notification-architecture"
      title="Notification policy and delivery in one installation"
      description="Flux applies Fleet policy to a baseline Secret. The backend combines it with Admin Console destination settings and writes a runtime Secret. Local Alertmanager reads the runtime Secret and receives classified alerts from local Prometheus. It notifies Slack and optionally Opsgenie for classified P1 and P2 incidents."
      caption="Repeat this configuration per installation. Fleet owns policy; console destination settings persist in the separate runtime Secret."
      viewBox="0 0 900 650"
    >
      <DiagramEdge d="M260 100 H330" kind="control" />
      <DiagramEdge d="M570 100 H640" kind="control" />
      <DiagramEdge points={[[760, 140], [760, 245], [575, 245]]} kind="control" />
      <DiagramEdge d="M260 245 H325" kind="control" />
      <DiagramEdge points={[[450, 290], [450, 309], [760, 309], [760, 360]]} kind="control" />
      <DiagramEdge d="M260 400 H330" />
      <DiagramEdge d="M640 400 H570" kind="control" />
      <DiagramEdge points={[[414, 440], [414, 475], [295, 475], [295, 510]]} />
      <DiagramEdge points={[[486, 440], [486, 475], [605, 475], [605, 510]]} />
      <DiagramSectionLabel label="POLICY AND DESTINATION CONFIGURATION" lineTo={872} x={28} y={28} />
      <DiagramNode icon={GitBranch} title="Fleet repository" detail="rules and routing policy" tone="source" x={20} y={60} width={240} height={80} />
      <DiagramNode icon={FluxIcon} title="Flux" detail="local reconciliation" x={330} y={60} width={240} height={80} />
      <DiagramNode icon={KeyRound} title="Baseline Secret" detail="Fleet managed" tone="storage" x={640} y={60} width={240} height={80} />
      <DiagramNode icon={AppWindow} title="Admin Console" detail={["destination credentials", "enable or disable delivery"]} x={20} y={200} width={240} height={90} />
      <DiagramNode icon={Settings2} title="Backend reconciler" detail={["merge and validate", "preserve last valid config"]} tone="accent" x={325} y={200} width={250} height={90} />
      <DiagramSectionLabel label="LOCAL ALERT EVALUATION AND DELIVERY" lineTo={620} x={28} y={340} />
      <DiagramNode icon={ChartNoAxesCombined} title="Prometheus" detail="classified alerts" x={20} y={360} width={240} height={80} />
      <DiagramNode icon={Settings2} title="Alertmanager" detail="group and route" tone="accent" x={330} y={360} width={240} height={80} />
      <DiagramNode icon={KeyRound} title="Runtime Secret" detail="backend managed" tone="storage" x={640} y={360} width={240} height={80} />
      <DiagramNode icon={Bell} title="Slack" detail={["warnings and paging", "when enabled"]} tone="external" x={175} y={510} width={240} height={90} />
      <DiagramNode icon={Bell} title="Opsgenie" detail={["classified P1/P2 only", "when enabled"]} tone="external" x={485} y={510} width={240} height={90} />
    </ExplainerDiagram>
  );
}

export function AlertNotificationAdoption(): React.JSX.Element {
  return (
    <LinearFlowDiagram
      diagramId="alert-notification-adoption"
      title="Adopt console management in two phases"
      description="Inspect the existing policy. First deploy the baseline and backend reconciler. Verify the runtime Secret and successful synchronization before a separate Fleet change selects the runtime Secret. Then configure destinations and test delivery."
      caption="The runtime Secret must exist and validate before Alertmanager selects it. Keep the two Fleet reconciliations separate."
      sectionLabel="INSPECT · SEED · VERIFY · SWITCH · TEST"
      steps={[
        {title: 'Inspect', detail: ['existing policy', 'and destinations'], icon: Search},
        {title: 'Seed', detail: ['baseline and', 'reconciler'], tone: 'source', icon: Plus},
        {title: 'Verify', detail: ['runtime Secret', 'sync succeeds'], tone: 'accent', icon: CircleCheck},
        {title: 'Switch', detail: ['select runtime', 'in Alertmanager'], icon: RefreshCw},
        {title: 'Test', detail: ['destinations', 'and recovery'], tone: 'external', icon: Search},
      ]}
    />
  );
}
