import {
  AppWindow, Boxes, Building2, CircleCheck, Download, FileCode2, Globe, KeyRound, Laptop,
  LockKeyhole, Network, Router, Server, ShieldCheck, Terminal, Users,
} from 'lucide-react';
import React from 'react';

import {LinearFlowDiagram} from './FlowDiagram';
import {
  DiagramBoundary, DiagramCallout, DiagramEdge, DiagramNode, DiagramSectionLabel, ExplainerDiagram,
} from './index';
import styles from './styles.module.css';

export function VpnConnectDiagram(): React.JSX.Element {
  return (
    <LinearFlowDiagram
      diagramId="vpn-connect"
      title="Connect a device to a Project"
      sectionLabel="ONE PROFILE PER DEVICE"
      description="In Account, open VPN and choose a gateway. Download a profile for this device, import it into WireGuard or OpenVPN, connect, then test a Service in a Project the gateway lists for you."
      steps={[
        {title: 'Account → VPN', detail: ['Check the gateway', 'and Projects'], icon: Users},
        {title: 'Profile', detail: ['Choose client', 'and DNS settings'], icon: Download, tone: 'accent'},
        {title: 'VPN client', detail: ['Import the file', 'and connect'], icon: Laptop, tone: 'external'},
        {title: 'Private Service', detail: ['Test its address', 'or DNS name'], icon: CircleCheck, tone: 'storage'},
      ]}
      caption="A handshake confirms that the tunnel works. Test an authorized Service to confirm Project access."
    />
  );
}

export function VpnSharedDiagram(): React.JSX.Element {
  return (
    <ExplainerDiagram
      diagramId="vpn-shared-address"
      title="One address, separate Organization gateways"
      description="Two Organizations use the same public IPv4 address. UDP port 51820 leads to Acme's gateway and port 51821 leads to Birch's gateway. Acme attaches two Projects. Each Acme device can reach only the destinations its owner may use. Birch has a separate gateway, keys and Project."
      caption="The port selects the gateway. The gateway checks each device against its own Organization’s policy. The ports and addresses here are examples."
      viewBox="0 0 900 492"
    >
      <DiagramSectionLabel label="SHARED WIREGUARD ENDPOINT" x={28} y={28} lineTo={872} />
      <DiagramBoundary label="ACME" labelWidth={74} x={330} y={56} width={544} height={228} />
      <DiagramBoundary label="BIRCH" labelWidth={80} x={330} y={308} width={544} height={158} />
      <DiagramEdge points={[[131, 201], [131, 180], [354, 180]]} label="UDP 51820" labelWidth={106} labelX={242} labelY={160} />
      <DiagramEdge points={[[131, 295], [131, 400], [354, 400]]} label="UDP 51821" labelWidth={106} labelX={242} labelY={380} />
      <DiagramEdge points={[[564, 180], [611, 180], [611, 132], [658, 132]]} kind="data" />
      <DiagramEdge points={[[564, 180], [611, 180], [611, 228], [658, 228]]} kind="data" />
      <DiagramEdge d="M564 400 H658" kind="data" />
      <DiagramNode x={26} y={201} width={210} height={94} title="Shared IPv4" icon={Globe} tone="external" detail={['203.0.113.8', 'vpn.example.com']} />
      <DiagramNode x={354} y={137} width={210} height={86} title="Team gateway" icon={Router} tone="accent" detail={['Acme devices', 'and access rules']} />
      <DiagramNode x={658} y={96} width={192} height={72} title="Backend" icon={Server} detail="Project" />
      <DiagramNode x={658} y={192} width={192} height={72} title="Analytics" icon={Boxes} detail="Project" />
      <DiagramNode x={354} y={357} width={210} height={86} title="Ops gateway" icon={Router} tone="accent" detail={['Birch devices', 'and access rules']} />
      <DiagramNode x={658} y={364} width={192} height={72} title="Production" icon={Server} detail="Project" />
    </ExplainerDiagram>
  );
}

export function VpnForwardingDiagram(): React.JSX.Element {
  const rules = [
    {client: 'WireGuard', external: 'UDP 51820', platform: 'UDP 52000'},
    {client: 'OpenVPN', external: 'UDP 1194', platform: 'UDP 52001'},
    {client: 'OpenVPN', external: 'TCP 443', platform: 'TCP 52002'},
  ];
  return (
    <ExplainerDiagram
      diagramId="vpn-port-forwarding"
      title="Three ports on one VPN gateway"
      description="Clients connect to vpn.example.com. The router forwards WireGuard from UDP 51820 to UDP 52000, OpenVPN from UDP 1194 to UDP 52001 and OpenVPN from TCP 443 to TCP 52002 on the team gateway."
      caption="Each row is one forwarding rule. Use the address shown under Forward to for all three destinations. Keep UDP or TCP the same on both sides."
      viewBox="0 0 840 336"
      minWidth={840}
      compact={
        <div className={styles.stack} data-diagram-stack>
          <strong>EXTERNAL PORT → PLATFORM PORT</strong>
          <div style={{display: 'grid', gap: 8}}>
            {rules.map(({client, external, platform}) => (
              <div className={styles.step} data-tone="default" key={external}>
                <div className={styles.stepIcon}>
                  <Router aria-hidden="true" size={20} />
                </div>
                <div>
                  <strong>{client}</strong>
                  <span>{external} → {platform}</span>
                </div>
              </div>
            ))}
          </div>
        </div>
      }
    >
      <DiagramSectionLabel label="DEVICE PROFILE" x={24} y={28} lineTo={248} />
      <DiagramSectionLabel label="EXTERNAL PORT" x={320} y={28} lineTo={520} />
      <DiagramSectionLabel label="PLATFORM PORT" x={592} y={28} lineTo={816} />
      {rules.map(({client, external, platform}, index) => {
        const y = 60 + index * 90;
        return (
          <React.Fragment key={external}>
            <DiagramEdge points={[[248, y + 36], [320, y + 36]]} kind="data" />
            <DiagramEdge points={[[520, y + 36], [592, y + 36]]} kind="data" />
            <DiagramNode x={24} y={y} width={224} height={72} title={client} detail="vpn.example.com" icon={Laptop} />
            <DiagramNode x={320} y={y} width={200} height={72} title={external} detail="Router" icon={Router} tone="external" />
            <DiagramNode x={592} y={y} width={224} height={72} title={platform} detail="team gateway" icon={Server} tone="accent" />
          </React.Fragment>
        );
      })}
    </ExplainerDiagram>
  );
}

export function VpnConsoleDiagram(): React.JSX.Element {
  return (
    <ExplainerDiagram
      diagramId="vpn-console-paths"
      title="Two paths to the same tenant console"
      description="With device DNS the browser uses the normal HTTPS endpoint. With VPN DNS on an enabled gateway, the same console hostname resolves to the tunnel gateway. The gateway relays HTTPS to a private listener for console, login and API hosts. Both paths use the usual sign-in. Administration stays on its existing path."
      caption="Use the usual HTTPS URL on both paths. The browser checks the certificate for that name, and the console checks the signed-in user’s permissions."
      viewBox="0 0 900 460"
    >
      <DiagramSectionLabel label="DEVICE DNS · DIRECT ACCESS" x={28} y={28} lineTo={872} />
      <DiagramSectionLabel label="VPN DNS · CONNECTED DEVICE" x={28} y={198} lineTo={872} />
      {[62, 232].map((y) => (
        <React.Fragment key={y}>
          <DiagramEdge d={`M236 ${y + 46} H344`} label="HTTPS" labelWidth={72} labelX={290} labelY={y + 27} />
          <DiagramEdge d={`M556 ${y + 46} H664`} kind="data" />
          <DiagramNode x={28} y={y} width={208} height={92} title="Browser" icon={AppWindow} tone="external" detail="Console URL" />
          <DiagramNode x={664} y={y} width={208} height={92} title="Tenant console" icon={KeyRound} detail={['Sign-in and', 'authorized API']} />
        </React.Fragment>
      ))}
      <DiagramNode x={344} y={62} width={212} height={92} title="Direct listener" icon={Globe} detail={['Usual address', 'and access rules']} />
      <DiagramNode x={344} y={232} width={212} height={92} title="VPN gateway" icon={LockKeyhole} tone="accent" detail={['TLS relay to', 'private listener']} />
      <DiagramCallout x={28} y={360} width={844} height={70} title="Platform administration stays separate" detail="The VPN listener serves the tenant console, sign-in and API. The admin URL keeps its existing route." />
    </ExplainerDiagram>
  );
}

export function VpnInstallDiagram(): React.JSX.Element {
  return (
    <LinearFlowDiagram
      diagramId="vpn-install"
      title="From installation to the first Shared gateway"
      sectionLabel="PLATFORM SETUP AND TENANT HANDOFF"
      description="The operator selects VPN during bootstrap. Flux creates the internal Organization and its edge Project, then the shared external IP. An Organization administrator creates the first tenant gateway and attaches a Project."
      steps={[
        {title: 'Bootstrap', detail: ['Select --vpn', 'and the network'], icon: Terminal, tone: 'source'},
        {title: 'Edge Project', detail: ['Flux creates', 'platform-vpn/edge'], icon: Building2},
        {title: 'Shared address', detail: ['Flux provisions', 'vpn-shared'], icon: Globe, tone: 'accent'},
        {title: 'Tenant gateway', detail: ['Create a gateway', 'and attach Projects'], icon: Router},
      ]}
      caption="The installer prepares the shared address. Each Organization decides which Projects to attach and who can connect."
    />
  );
}

export function VpnPolicyDiagram(): React.JSX.Element {
  return (
    <ExplainerDiagram
      diagramId="vpn-policy"
      title="How a gateway decides what a device can reach"
      description="The manager connects each ready Project network to the gateway. The access service combines membership, gateway policy, grants and device state into a peer set. The gateway applies the peer set to traffic and DNS. A device can use only its allowed destinations on the attached networks."
      caption="Changing a role or revoking a device updates the running gateway. A WireGuard profile needs a new route when an additional Project network becomes available."
      viewBox="0 0 900 430"
    >
      <DiagramSectionLabel label="CONFIGURATION AND POLICY" x={28} y={28} lineTo={872} />
      <DiagramNode x={28} y={60} width={250} height={92} icon={FileCode2} title="Manager" detail={['Gateway and', 'Project attachments']} />
      <DiagramNode x={325} y={60} width={250} height={92} icon={Users} title="Access service" detail={['Devices, membership,', 'roles and grants']} />
      <DiagramNode x={622} y={60} width={250} height={92} icon={ShieldCheck} title="VPNPeerSet" detail={['Per-device rules', 'and expiry']} tone="storage" />
      <DiagramEdge d="M575 106 H622" kind="control" />
      <DiagramEdge points={[[153, 152], [153, 222], [396, 222], [396, 302]]} kind="control" label="Project links" labelWidth={122} labelX={269} labelY={203} />
      <DiagramEdge points={[[747, 152], [747, 222], [504, 222], [504, 302]]} kind="control" label="Access rules" labelWidth={124} labelX={626} labelY={203} />
      <DiagramSectionLabel label="TRAFFIC" x={28} y={273} lineTo={275} />
      <DiagramNode x={28} y={302} width={227} height={96} title="Client" icon={Laptop} tone="external" detail={['WireGuard', 'or OpenVPN']} />
      <DiagramNode x={325} y={302} width={250} height={96} title="VPN gateway" icon={Router} tone="accent" detail={['Tunnel DNS', 'and packet filters']} />
      <DiagramNode x={645} y={302} width={227} height={96} title="Allowed targets" icon={Network} detail={['Project addresses', 'and Services']} />
      <DiagramEdge d="M255 350 H325" />
      <DiagramEdge d="M575 350 H645" kind="data" />
    </ExplainerDiagram>
  );
}
