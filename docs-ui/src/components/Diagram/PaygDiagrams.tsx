import {BlockStorage, Bucket, ServiceGrid} from '../Workspace/product';
import {AppWindow, ArchiveRestore, Boxes, ChartNoAxesCombined, CircleCheck, CircleX, Clock3, CreditCard, Database, FileBadge, Globe, Network, Search, Webhook} from 'lucide-react';
import React from 'react';

import {
  DiagramBoundary,
  DiagramCallout,
  DiagramEdge,
  DiagramNode,
  DiagramSectionLabel,
  ExplainerDiagram,
} from './index';
import {LinearFlowDiagram} from './FlowDiagram';

export function PaygPipelineDiagram(): React.JSX.Element {
  return (
    <ExplainerDiagram
      caption="Usage is measured continuously, proven one UTC hour at a time, and priced only after the month's completeness cutoff. Finance approval, or automatic issuance for an enrolled payer, turns the frozen statement into an invoice."
      description="Four kinds of source feed PAYG: the cluster inventory for CPU, memory, public IPv4 and local-path volumes; Ceph for RBD block images, RGW buckets and backups; stock Loki and Mimir for log writes and active metric series; and managed services for plan and Kubernetes management fees. The minute collector in kube-dc-metering reads the inventory every minute and writes hour segments and hourly receipts. Five-minute evidence workers capture the other sources at thirteen boundaries per hour and project proven hours. Both write to the metering database, which holds the usage journal, retained evidence, proofs, hourly receipts, rollups and the decision index. The settlement worker prepares each closed hour during the month. After the cutoff it seals a paid or free decision for every organization, meter and hour, rates the paid hours and finalizes the statement. The statement is approved by finance, or automatically for an enrolled payer, exported as a Stripe invoice and reconciled until it is paid."
      diagramId="payg-pipeline"
      minWidth={900}
      title="From a resource to a paid invoice"
      viewBox="0 0 900 844"
    >
      <DiagramEdge d="M127 166 V224" kind="data" />
      <DiagramEdge points={[[342, 166], [342, 195], [500, 195], [500, 224]]} kind="data" />
      <DiagramEdge d="M557 166 V224" kind="data" />
      <DiagramEdge d="M772 166 V224" kind="data" />
      <DiagramEdge d="M330 306 V354" kind="data" />
      <DiagramEdge d="M570 306 V354" kind="data" />
      <DiagramEdge d="M220 436 V494" kind="primary" />
      <DiagramEdge d="M290 535 H320" kind="primary" />
      <DiagramEdge d="M580 535 H610" kind="primary" />
      <DiagramEdge d="M740 576 V634" kind="control" />
      <DiagramEdge d="M610 675 H580" kind="primary" />
      <DiagramEdge d="M320 675 H290" kind="primary" />
      <DiagramSectionLabel label="MEASURE · PROVE EACH HOUR · SEAL · RATE · INVOICE" lineTo={872} x={28} y={28} />
      <DiagramNode tile icon={Boxes} detail={['CPU · memory · IPv4', 'local-path volumes']} height={106} title="Cluster inventory" width={195} x={30} y={60} />
      <DiagramNode tile icon={BlockStorage} detail={['RBD block images', 'RGW and backups']} height={106} title="Ceph storage" width={195} x={245} y={60} />
      <DiagramNode tile icon={ChartNoAxesCombined} detail={['Loki chunk writes', 'Mimir series']} height={106} title="Logs and metrics" width={195} x={460} y={60} />
      <DiagramNode tile icon={ServiceGrid} detail={['service plan fees', 'Kubernetes fees']} height={106} title="Managed services" width={195} x={675} y={60} />
      <DiagramNode detail={['kube-dc-metering · 1 min', 'hour segments · receipts']} height={82} icon={Clock3} title="Minute collector" width={400} x={30} y={224} />
      <DiagramNode detail={['five-minute captures', '13 boundaries per hour']} height={82} icon={Database} title="Evidence workers" width={400} x={470} y={224} />
      <DiagramNode detail={['journal · evidence · proofs', 'receipts · rollups · decisions']} height={82} icon={Database} title="Metering database" tone="storage" width={600} x={150} y={354} />
      <DiagramNode icon={Globe} detail={['latest closed hour', 'during the month']} height={82} title="Hourly preparation" width={260} x={30} y={494} />
      <DiagramNode icon={FileBadge} detail={['after the cutoff', 'paid or free per hour']} height={82} title="Seal and rate" tone="accent" width={260} x={320} y={494} />
      <DiagramNode icon={Boxes} detail={['frozen exact total', 'statement key']} height={82} title="Finalize" width={260} x={610} y={494} />
      <DiagramNode icon={CreditCard} detail={['invoice paid', 'payment hold cleared']} height={82} title="Payment" width={260} x={30} y={634} />
      <DiagramNode icon={CreditCard} detail={['cents at export', 'reconciled status']} height={82} title="Stripe invoice" tone="external" width={260} x={320} y={634} />
      <DiagramNode icon={AppWindow} detail={['finance, or automatic', 'for enrolled payers']} height={82} title="Approve" width={260} x={610} y={634} />
      <DiagramCallout detail="A measurement gap frees the whole meter-hour; contradictory evidence stops the statement." height={64} title="Unknown is never zero" width={840} x={30} y={754} />
    </ExplainerDiagram>
  );
}

export function PaygMinuteSegmentsDiagram(): React.JSX.Element {
  return (
    <ExplainerDiagram
      caption="The collector evaluates every organization every minute in memory and persists only hour-bounded segments. One fenced writer commits closed segments, checkpoints and coverage in one transaction per organization tick."
      description="Every minute the kube-dc-metering collector lists Organizations, Projects, Namespaces and the resources it prices from the Kubernetes API, and reads kube-state-metrics resource requests from Prometheus. It evaluates one minute per organization in memory. Consecutive identical minutes of one component form a segment that never crosses a UTC hour boundary; a change of quantity, owner, price revision, or a missed minute closes the segment. Every five minutes, at each hour boundary and on shutdown, the single fenced writer commits, per organization, the closed segments into the usage journal, replaces the organization's checkpoint of open segments, and writes the coverage of completed hours as a sixty-bit minute map per meter family."
      diagramId="payg-minute-segments"
      minWidth={900}
      title="Minute collection becomes hour segments"
      viewBox="0 0 900 690"
    >
      <DiagramEdge d="M250 151 H290" kind="data" />
      <DiagramEdge points={[[250, 271], [330, 271], [330, 207]]} kind="data" />
      <DiagramEdge d="M560 166 H590" kind="primary" />
      <DiagramEdge d="M725 207 V250" kind="primary" />
      <DiagramEdge points={[[640, 332], [640, 385], [260, 385], [260, 465]]} kind="data" />
      <DiagramEdge points={[[725, 332], [725, 400], [450, 400], [450, 465]]} kind="data" />
      <DiagramEdge d="M810 332 V465" kind="data" />
      <DiagramSectionLabel label="EVERY MINUTE IN MEMORY · EVERY FIVE MINUTES IN ONE TRANSACTION" lineTo={872} x={28} y={28} />
      <DiagramBoundary height={290} label="KUBE-DC-METERING · ONE FENCED WRITER" labelWidth={350} width={610} x={270} y={70} />
      <DiagramBoundary height={170} label="METERING DATABASE" labelWidth={190} width={860} x={20} y={410} />
      <DiagramNode detail={['orgs · projects', 'pods · VMs · PVCs']} height={82} icon={Webhook} title="Kubernetes API" width={220} x={30} y={110} />
      <DiagramNode detail={['kube-state-metrics', 'requests · phase']} height={82} icon={ChartNoAxesCombined} title="Prometheus" width={220} x={30} y={230} />
      <DiagramNode icon={Clock3} detail={['one minute per org', 'rate × 60 s per item']} height={82} title="Minute evaluation" width={270} x={290} y={125} />
      <DiagramNode icon={Network} detail={['closes on change, gap', 'or the end of the hour']} height={82} title="Hour segments" width={270} x={590} y={125} />
      <DiagramNode icon={Boxes} detail={['fence · segments', 'checkpoint · coverage']} height={82} title="Tick transaction" tone="accent" width={270} x={590} y={250} />
      <DiagramNode icon={ChartNoAxesCombined} detail={['immutable segment rows', 'one id per window']} height={82} title="Usage journal" tone="storage" width={260} x={40} y={465} />
      <DiagramNode icon={Search} detail={['one row per org', 'open segments · cursor']} height={82} title="Checkpoint" tone="storage" width={260} x={320} y={465} />
      <DiagramNode icon={Clock3} detail={['60-bit minute map', 'per family and hour']} height={82} title="Coverage hours" tone="storage" width={260} x={600} y={465} />
      <DiagramCallout detail="A missed minute closes the segment and stays a coverage gap. Nothing is charged for it." height={64} title="An unobserved minute is never a zero" width={840} x={30} y={605} />
    </ExplainerDiagram>
  );
}

const BOUNDARY_LABELS = ['00', '05', '10', '15', '20', '25', '30', '35', '40', '45', '50', '55', '00'];

export function PaygSourceHourDiagram(): React.JSX.Element {
  return (
    <ExplainerDiagram
      caption="A storage, fee or telemetry hour is proven only from all thirteen five-minute boundaries. Each boundary is captured once, retained exactly, and shared with the neighbouring hour."
      description="One UTC hour H has thirteen five-minute boundaries: H:00, H:05 and so on to H:55, plus the next hour's H:00. The first and last boundaries are shared with the neighbouring hours. A task in kube-dc-metering captures the source at each boundary and retains the exact capture with its ownership bindings. After the hour closes, a worker builds a source-hour proof that requires all thirteen boundaries and a reconciled payer for every quantity. A proven hour is projected into usage rows per organization and Project. Capacity is integrated with the trapezoid rule: each of the twelve intervals contributes the sum of its two samples times 150 seconds, so endpoints weigh 150 seconds and interior samples 300 seconds."
      diagramId="payg-source-hour"
      minWidth={900}
      title="One source hour, thirteen boundaries"
      viewBox="0 0 900 504"
    >
      <DiagramEdge d="M225 315 H245" kind="primary" />
      <DiagramEdge d="M440 315 H460" kind="primary" />
      <DiagramEdge d="M655 315 H675" kind="primary" />
      <DiagramSectionLabel label="ONE UTC HOUR · H:00 TO THE NEXT H:00" lineTo={872} x={28} y={28} />
      {BOUNDARY_LABELS.map((label, index) => (
        <DiagramNode
          height={46}
          key={`payg-boundary-${index}`}
          title={label}
          tone={index === 0 || index === 12 ? 'accent' : 'default'}
          width={56}
          x={32 + index * 65}
          y={62}
        />
      ))}
      <DiagramCallout detail="Endpoints are shared with neighbouring hours. One missing boundary leaves the hour incomplete." height={64} title="Thirteen of thirteen, or the hour is not proven" width={840} x={30} y={130} />
      <DiagramSectionLabel label="CAPTURE · RETAIN · PROVE · PROJECT" lineTo={872} x={28} y={230} />
      <DiagramNode tile icon={Boxes} detail={['metering task, every 5 min', 'read-only access']} height={106} title="Capture" width={195} x={30} y={262} />
      <DiagramNode tile icon={ArchiveRestore} detail={['exact and retained', 'owner bindings']} height={106} title="Original" tone="storage" width={195} x={245} y={262} />
      <DiagramNode tile icon={CircleCheck} detail={['13 of 13 present', 'payer reconciled']} height={106} title="Hour proof" tone="accent" width={195} x={460} y={262} />
      <DiagramNode tile icon={ChartNoAxesCombined} detail={['usage rows per', 'org and Project']} height={106} title="Projection" width={195} x={675} y={262} />
      <DiagramCallout detail="Byte-seconds = sum over 12 intervals of (left + right sample) × 150 s." height={64} title="Capacity is integrated, not averaged" width={840} x={30} y={409} />
    </ExplainerDiagram>
  );
}

export function PaygMeterHourDecisionDiagram(): React.JSX.Element {
  return (
    <ExplainerDiagram
      caption="Every organization, meter and UTC hour receives exactly one sealed decision. Complete evidence is charged, a measurement gap is free and disclosed, and an integrity error stops the statement until an operator resolves it."
      description="The decision unit is one organization, one meter and one UTC hour across all Projects, resources and sources. When every required source is complete and reconciled, the hour is paid and rated at the exact rate-card price; cents are rounded only at export. When a typed measurement gap exists, the whole meter-hour is free, including any observed part, and the statement lists it with its reason; it can never be charged later. When evidence is contradictory or corrupt, a product is unpriced, or source authority is invalid, the hour is an error, the period cannot finalize, and an operator must resolve it. Decisions are sealed after the completeness cutoff."
      diagramId="payg-meter-hour-decision"
      minWidth={900}
      title="Paid, free or blocked: the meter-hour rule"
      viewBox="0 0 900 580"
    >
      <DiagramEdge points={[[420, 142], [420, 180], [160, 180], [160, 230]]} kind="control" />
      <DiagramEdge d="M450 142 V230" kind="control" />
      <DiagramEdge points={[[480, 142], [480, 180], [740, 180], [740, 230]]} kind="control" tone="danger" />
      <DiagramEdge d="M160 312 V380" kind="primary" />
      <DiagramEdge d="M450 312 V380" kind="primary" />
      <DiagramEdge d="M740 312 V380" kind="primary" tone="danger" />
      <DiagramSectionLabel label="ONE DECISION PER ORGANIZATION · METER · UTC HOUR" lineTo={872} x={28} y={28} />
      <DiagramNode icon={ChartNoAxesCombined} detail={['one organization', 'one meter · one hour']} height={82} title="Meter-hour" tone="accent" width={260} x={320} y={60} />
      <DiagramNode icon={CircleCheck} detail={['every source complete', 'and reconciled']} height={82} title="Paid" width={260} x={30} y={230} />
      <DiagramNode icon={Boxes} detail={['typed measurement gap', 'whole hour, disclosed']} height={82} title="Free" width={260} x={320} y={230} />
      <DiagramNode icon={CircleX} detail={['conflict · corrupt data', 'unpriced · bad authority']} height={82} title="Blocked" tone="external" width={260} x={610} y={230} />
      <DiagramNode icon={Boxes} detail={['exact price × quantity', 'cents at export']} height={82} title="Rated line" width={260} x={30} y={380} />
      <DiagramNode icon={Clock3} detail={['listed with a reason', 'never charged later']} height={82} title="Free hour on statement" width={260} x={320} y={380} />
      <DiagramNode icon={Clock3} detail={['period cannot finalize', 'operator resolves']} height={82} title="Statement waits" tone="external" width={260} x={610} y={380} />
      <DiagramCallout detail="After the cutoff, late evidence cannot turn a free hour into a charge." height={64} title="Decisions are sealed once" width={840} x={30} y={490} />
    </ExplainerDiagram>
  );
}

export function PaygMonthCloseDiagram(): React.JSX.Element {
  return (
    <LinearFlowDiagram
      caption="Most of the work happens hour by hour during the month. After the cutoff, the worker only classifies the remaining hours, seals the decisions, rates and freezes the statement."
      description="During the month, collectors write hourly receipts and evidence workers write source-hour proofs and payable projections. The settlement worker prepares the latest closed hour on each pass, about four minutes after the hour ends. At the end of the month plus the configured cutoff, the worker classifies the month in two-hour slices, re-checks hours whose evidence changed, and seals the paid or free decision index in one write. It then rates the paid hours and finalizes the statement with a frozen total and statement key."
      diagramId="payg-month-close"
      sectionLabel="DURING THE MONTH · AFTER THE CUTOFF"
      steps={[
        {title: 'Every hour', detail: ['receipts', 'proofs · rollups'], tone: 'source', icon: Clock3},
        {title: 'Prepare', detail: ['latest closed', 'hour, each pass'], icon: Boxes},
        {title: 'Cutoff', detail: ['end of month', '+ cutoff'], tone: 'accent', icon: Clock3},
        {title: 'Seal', detail: ['2-hour slices', 'one index write'], icon: FileBadge},
        {title: 'Finalize', detail: ['rate paid hours', 'freeze total'], icon: Boxes},
      ]}
      title="Why the month closes quickly"
    />
  );
}

export function PaygInvoiceLifecycleDiagram(): React.JSX.Element {
  return (
    <LinearFlowDiagram
      caption="A finalized statement is immutable. Approval saves a snapshot of it; export creates one Stripe invoice per statement key, and reconciliation follows Stripe until the invoice is paid."
      description="A finalized settlement period has a frozen total and a statement key. Finance approves the exact key in the admin console, or the exporter approves automatically for an enrolled payer, and an immutable snapshot is saved with the approval. The exporter rounds the net to cents once, creates and finalizes one Stripe invoice for the statement key, and marks the period exported. When Stripe reports the invoice open or finalized, the period is acknowledged. When the invoice is paid, the payment state updates and any payment hold is released."
      diagramId="payg-invoice-lifecycle"
      relationships={[{kind: 'control'}, {kind: 'data'}, {kind: 'asynchronous'}, {kind: 'asynchronous'}]}
      sectionLabel="FINALIZE · APPROVE · EXPORT · RECONCILE"
      steps={[
        {title: 'Finalized', detail: ['frozen total', 'statement key'], icon: Boxes},
        {title: 'Approved', detail: ['finance or', 'automatic'], tone: 'accent', icon: CircleCheck},
        {title: 'Exported', detail: ['Stripe invoice', 'cents rounded'], tone: 'external', icon: Network},
        {title: 'Acknowledged', detail: ['invoice seen', 'open in Stripe'], icon: CircleCheck},
        {title: 'Paid', detail: ['payment state', 'hold released'], tone: 'source', icon: CircleCheck},
      ]}
      title="From a frozen statement to a paid invoice"
    />
  );
}

export function PaygWorkloadsDiagram(): React.JSX.Element {
  return (
    <ExplainerDiagram
      caption="Two long-running Deployments and a few CronJobs make up PAYG. Every workload connects to the metering database with its own small pool and verified TLS."
      description="In the monitoring namespace, the kube-dc-metering Deployment runs the minute collector, the producer and billing APIs, journal rollups and the Stripe exporter. It also runs the five-minute storage captures and fee censuses. The kube-dc-settlement-worker Deployment runs the monthly settlement schedule and the hour proof and payable projector passes that turn closed hours into proofs and usage rows. Stock telemetry CronJobs record log and metric usage; evidence upkeep CronJobs maintain the hot archive. All of them write to the PostgreSQL metering database. The exporter creates invoices in Stripe, and finished evidence moves to object-locked, KMS-encrypted object storage."
      diagramId="payg-workloads"
      minWidth={900}
      title="What runs for PAYG"
      viewBox="0 0 900 760"
    >
      <DiagramEdge d="M170 482 V540" kind="data" />
      <DiagramEdge d="M450 482 V540" kind="data" />
      <DiagramEdge d="M580 581 H600" kind="data" />
      <DiagramSectionLabel label="MONITORING NAMESPACE · ONE DATABASE" lineTo={872} x={28} y={28} />
      <DiagramBoundary height={432} label="DEPLOYMENTS AND CRONJOBS" labelWidth={260} width={860} x={20} y={50} />
      <DiagramNode detail={['collector · producer API', 'billing API · exporter']} height={82} icon={ChartNoAxesCombined} title="kube-dc-metering" tone="accent" width={400} x={40} y={100} />
      <DiagramNode detail={['/payg-statement schedule', 'open · prepare · seal']} height={82} icon={ChartNoAxesCombined} title="Settlement worker" tone="accent" width={400} x={460} y={100} />
      <DiagramNode icon={BlockStorage} detail={['RBD · RGW, in metering', 'every 5 minutes']} height={82} title="Storage captures" width={260} x={40} y={230} />
      <DiagramNode icon={CreditCard} detail={['services · K8s, in metering', 'every 5 minutes']} height={82} title="Fee censuses" width={260} x={320} y={230} />
      <DiagramNode icon={ChartNoAxesCombined} detail={['stock Loki · Mimir', 'hourly at :05']} height={82} title="Telemetry" width={260} x={600} y={230} />
      <DiagramNode icon={CircleCheck} detail={['in settlement worker', 'every 5 minutes']} height={82} title="Hour proofs" width={260} x={40} y={360} />
      <DiagramNode icon={ChartNoAxesCombined} detail={['in settlement worker', 'latest two hours']} height={82} title="Payable projector" width={260} x={320} y={360} />
      <DiagramNode icon={Database} detail={['hot archive · GC', 'every 5 minutes']} height={82} title="Evidence upkeep" width={260} x={600} y={360} />
      <DiagramNode icon={CreditCard} detail={['invoices', 'signed webhooks']} height={82} title="Stripe" tone="external" width={260} x={40} y={540} />
      <DiagramNode detail={['journal · evidence', 'verified TLS']} height={82} icon={Database} title="PostgreSQL" tone="storage" width={260} x={320} y={540} />
      <DiagramNode detail={['object-locked copies', 'KMS-encrypted']} height={82} icon={Bucket} title="Object storage" tone="storage" width={260} x={600} y={540} />
      <DiagramCallout detail="Customer workloads, logs and metrics never wait for PAYG, its database or Stripe." height={64} title="Billing stays outside the write path" width={840} x={30} y={665} />
    </ExplainerDiagram>
  );
}
