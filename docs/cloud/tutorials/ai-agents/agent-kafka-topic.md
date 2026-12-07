---
title: Create Kafka, a topic, and a producer from one prompt
description: Ask an AI agent connected to Kube-DC for a development Kafka, a topic, and three test messages. The agent uses only its Kube-DC tools and keeps the password in its Secret.
sidebar_position: 103
wrapperClassName: tutorial-page
---

# Create Kafka, a topic, and a producer from one prompt

This tutorial is for a Project member who uses an AI agent, such as Claude
Code, with the Kube-DC MCP server. After you read it, you can ask the agent for
a development Kafka, a topic, and test messages in one prompt.

The agent orders the Kafka with `create_managed_service` and waits until it is
ready. Then it runs two short jobs. One creates the topic and sends three
messages. The other reads them back. The jobs read the admin login from the
Secret of the service, so no password is printed.

On kube-dc.cloud, the Kafka was ready about six and a half minutes after the
request. The answer arrived 9 minutes 30 seconds after the request.

## Before you start

You need the following:

- Claude Code connected to your Project as an MCP server. See
  [Connect Claude Code to your Project](../get-started/connect-claude-code.md).
- Room in your pool for a development Kafka. Its pods request about 0.65 CPU
  and 1.75 GiB of memory, plus a 10 GiB volume.

## Ask the agent

1. In the folder where you added the server, start Claude Code.
2. Send a message like this one:

   ```text
   Use only your Kube-DC tools, no kubectl or other shell commands. Create a development Kafka called reels-stream (deleting it later should delete its data; I accept the price). Then make a topic called orders, send three test messages to it from a short job, and read them back. Answer in a few lines: the bootstrap address, the topic, and the three messages read back. Never print passwords.
   ```

   ![Claude Code with the request for a development Kafka, a topic, and three test messages](../../images/tutorials/agent-kafka-topic-1-prompt.jpg)

3. Wait for the agent. It orders the Kafka and waits until it is ready.

   ![Claude Code shows that the create_managed_service task for reels-stream completed](../../images/tutorials/agent-kafka-topic-2-ready.jpg)

4. Wait while the agent runs the producer job and the consumer job.

   ![Claude Code shows the topic orders created, the producer job finished, and the consumer job running](../../images/tutorials/agent-kafka-topic-3-jobs.jpg)

5. Read the answer.

   ![The answer gives the bootstrap address, the topic orders, and the three messages read back](../../images/tutorials/agent-kafka-topic-4-answer.jpg)

## Check the result

The agent gave this answer:

```text
● I created the development Kafka
  reels-stream and the orders topic. All
  three test messages sent by the job came
  back when I read the topic.
  - Bootstrap address: mss-v1-kf-…-kafka-bootstrap.<organization>-<project>.svc:9093
    (only reachable inside the project,
    using TLS and a SCRAM-SHA-512 login)
  - Topic: orders (1 partition, replication factor 1)
  - Messages read back:
    - offset 0: order-1: 2x espresso
    - offset 1: order-2: 1x croissant
    - offset 2: order-3: 3x latte
```

In the address, `<organization>-<project>` is your Organization name and your
Project name, joined by a hyphen.

## Plan usage

On kube-dc.cloud, the pods of the Kafka requested the following:

| Component | CPU | Memory |
|---|---|---|
| Broker | 500m | 1 GiB |
| KRaft controller | 100m | 512 MiB |
| Entity operator | 50m | 256 MiB |

Together, this is about 0.65 CPU and 1.75 GiB, plus the volume of the broker.
The two jobs ran once and finished.

## Troubleshooting

The common problems are these:

- **The agent uses `kubectl`**: if your shell has a kubeconfig, an agent can
  use it. Say "use only your Kube-DC tools" to keep it on the MCP server and the
  permissions of your Project.
- **The Kafka is not ready for minutes**: a development Kafka is ready in a few
  minutes. The agent waits for the create task to finish.
- **A job cannot sign in**: Kafka on Kube-DC uses TLS and SCRAM-SHA-512 on port
  9093. The credentials are in the Secret `<service>-admin`, where `<service>`
  is the service name. Pass them to the job as environment variables, never in
  the command.

## Clean up

To clean up, delete the following:

- The Kafka: go to **Managed services**, open the service, and delete it.
- The jobs `orders-produce` and `orders-consume`.

## Related tutorials

- [Create a managed Kafka service in the console](../data-services/managed-kafka-console.md)
- [Run a database migration from chat](agent-database-migration.md)
- [Schedule a nightly job from chat](agent-nightly-job.md)
