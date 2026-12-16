// SVG exports of Kube-DC's resource-icons, BucketIcon (SVG Repo) and engine-icons
// (Simple Icons 16.31.0, CC0, and the console's Valkey glyph). No UI runtime dependency.
import type {ComponentType, SVGProps} from 'react';
import Grid from './icons/ServiceGrid.svg';
import Chart from './icons/Overview.svg';
import Cluster from './icons/ManagedCluster.svg';
import VM from './icons/VirtualMachine.svg';
import Volume from './icons/BlockStorage.svg';
import S3 from './icons/Bucket.svg';
import Postgres from './icons/PostgreSQL.svg';
import Mysql from './icons/MySQL.svg';
import Cache from './icons/Valkey.svg';
import Analytics from './icons/ClickHouse.svg';
import Stream from './icons/Kafka.svg';
import Queue from './icons/RabbitMQ.svg';
import Search from './icons/OpenSearch.svg';
import Git from './icons/Forgejo.svg';

function resource(Glyph: ComponentType<SVGProps<SVGSVGElement>>) {
  return function ResourceIcon({size = 18, ...props}: SVGProps<SVGSVGElement> & {size?: number}) {
    return <Glyph width={size} height={size} aria-hidden="true" {...props} />;
  };
}
export const Overview = resource(Chart);
export const ServiceGrid = resource(Grid);
export const ManagedCluster = resource(Cluster);
export const VirtualMachine = resource(VM);
export const BlockStorage = resource(Volume);
export const Bucket = resource(S3);
export const PostgreSQL = resource(Postgres);
export const engines = {
  'managed-services-mysql-mariadb': resource(Mysql),
  'managed-services-valkey': resource(Cache),
  'managed-services-clickhouse': resource(Analytics),
  'managed-services-kafka': resource(Stream),
  'managed-services-rabbitmq': resource(Queue),
  'managed-services-opensearch': resource(Search),
  'managed-services-forgejo': resource(Git),
};
