---
title: Create a managed Kafka service in the console
description: Create a managed Apache Kafka service on the Dev plan in the Kube-DC console, with TLS and SASL. Its admin credentials are in a Kubernetes Secret, and only your Project can reach its address.
sidebar_position: 17
wrapperClassName: tutorial-page
---

# Create a managed Kafka service in the console

This tutorial is for a Project member who needs a message broker. After you
read it, you can create a managed Kafka service in the Kube-DC console and
connect to it from your Project.

You pick Kafka from the managed services catalog, choose the Dev plan, name
the service, and deploy it. On kube-dc.cloud, the service was ready about six
minutes after **Deploy**.

You need a Project with free CPU, memory, and storage in your plan for
0.5 vCPU, 1 GiB of memory, and 10 GiB of storage.

## Choose the size

1. In the console, open your Project.
2. In the managed services catalog, click **Kafka**. The **New managed
   service** dialog opens at step 2, **Size**.
3. Click the **Dev** card. The card states: 0.5 vCPU · 1 GiB, adjustable; no
   scheduled backups; storage expandable to 100 GiB.
4. Keep the default version, `4.3.1`.
5. Click **Continue**.

![The Size step for Kafka shows the Dev card with 0.5 vCPU, 1 GiB, and no scheduled backups, the Production card marked Recommended, and version 4.3.1](../../images/tutorials/managed-kafka-console-1-size.jpg)

## Name the service and set access

1. Enter a **Service name**, for example `reels-kafka`.
2. Under **Deliver credentials to**, keep **Kubernetes Secret**. The Secret
   is named `<name>-admin`, here `reels-kafka-admin`. The console states that
   it is "mounted as env, rotates in place".
3. Under **Reachability**, keep **Project only**. The service runs inside the
   network of your Project.
4. Check the summary: Kafka 4.3.1, tier Dev, 0.5 vCPU · 1 GiB, 10 GiB
   storage, 1 broker, backups off, network project only.
5. Click **Deploy reels-kafka**.

![The Name and access step shows the service name reels-kafka, the Secret reels-kafka-admin, Project only reachability, and the Deploy reels-kafka button](../../images/tutorials/managed-kafka-console-2-name-and-access.jpg)

## Wait until the service is ready

To follow the status, open **Managed services**. Kube-DC starts the broker
and its controller. On kube-dc.cloud, the service was **Ready** about six
minutes after **Deploy**.

While it starts, the service can show **Degraded** for a few minutes. It then
goes back to **Provisioning** and becomes **Ready**. Wait before you act on a
**Degraded** status.

![The Managed services list shows reels-kafka with Kafka 4.3.1 Provisioning on the Dev tier, next to other services in the same Project](../../images/tutorials/managed-kafka-console-3-services-list.jpg)

## Connect to Kafka

When the service is **Ready**, click its name. The **Connect** card shows the
bootstrap host, the Secret, and examples for **kcat**, **Node**, **Python**,
**Go**, and **.env**.

![The Connect card of the Ready Kafka service shows the kcat tab, the bootstrap address, the Secret reels-kafka-admin, TLS required, and a passed probe](../../images/tutorials/managed-kafka-console-4-connect.jpg)

The **kcat** example on the **Connect** card lists the brokers and topics.
It reads as follows, with the host replaced by placeholders:

```bash
# credentials come from Secret reels-kafka-admin, mounted as env
kcat -b <service>.<namespace>.svc:9093 -X security.protocol=SASL_SSL -X sasl.mechanism=SCRAM-SHA-512 \
  -X sasl.username="$KAFKA_USER" -X sasl.password="$KAFKA_PASSWORD" -L
```

In this example:

- `<service>` is the generated host name from the **Connect** card.
- `<namespace>` is `<organization>-<project>`.

Run the command from inside your Project, for example from a pod that has
the Secret mounted as environment variables. With **Project only**
reachability, the address does not work from your laptop.

## Service properties

The finished service has these properties:

- **Engine**: Kafka 4.3.1, tier **Dev**, 1 broker.
- **Login**: the admin login is in the Kubernetes Secret `reels-kafka-admin`
  in your Project.
- **Address**: a bootstrap address on port 9093, inside your Project only.
  The host name is generated. Copy it from the **Connect** card.
- **Security**: TLS and SASL are required, with `SASL_SSL` and
  `SCRAM-SHA-512`. The CA certificate is in a Secret named on the
  **Connect** card.
- **Backups**: the Dev plan has no scheduled backups.

## What the service uses from your plan

The service uses these resources:

| Resource | Amount |
|---|---|
| CPU | 0.5 vCPU |
| Memory | 1 GiB |
| Storage | 10 GiB |
| Public IPv4 | 0 |

The console states: "CPU, memory and storage are per data member. On Kube-DC
PAYG, resource cost changes with size and member count; the management fee
applies once per service within its published plan."

## Related tutorials

- [Create Kafka, a topic, and a producer from one prompt](../ai-agents/agent-kafka-topic.md)
- [Create a managed PostgreSQL database in the console](managed-postgresql-console.md)
- [What fits in a Dev Pool](../capacity-and-cost/what-fits-in-dev-pool.md)
- [Kafka](../../managed-services-kafka.md)
