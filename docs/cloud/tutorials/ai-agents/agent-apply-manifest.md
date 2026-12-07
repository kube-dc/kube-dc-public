---
title: Apply a Kubernetes manifest through your AI agent
description: Ask an AI agent connected to Kube-DC for a plain Kubernetes manifest and have it applied with the MCP apply tool. The Service gets an HTTPS hostname without a public IP.
sidebar_position: 91
wrapperClassName: tutorial-page
---

# Apply a Kubernetes manifest through your AI agent

This tutorial is for a Project member who uses an AI agent, such as Claude
Code, with the Kube-DC MCP server. After you read it, you can ask the agent to
write a plain Kubernetes manifest and apply it with its `apply_manifest` tool.

In this example, the agent writes a Deployment with two replicas of
`nginxdemos/hello` and a ClusterIP Service with an HTTPS annotation. It applies
both, waits for the pods and the hostname, and shows the YAML it applied. On
kube-dc.cloud, the answer arrived 81 seconds after the request.

## Before you start

You need the following:

- Claude Code connected to your Project as an MCP server. See
  [Connect Claude Code to your Project](../get-started/connect-claude-code.md).
- A Project role that can create Deployments and Services, such as the
  developer role or higher.

## Ask for the manifest

1. In the folder where you added the server, start Claude Code.
2. Send a message like this one:

   ```text
   Write a plain Kubernetes manifest, not deploy_app: a Deployment called reels-yaml running nginxdemos/hello on port 80 with 2 replicas, and a ClusterIP Service for it published on HTTPS through the shared gateway. Apply it with your apply tool, wait in the foreground until both pods are ready and the hostname answers, then show me the manifest you applied and the URL.
   ```

   ![Claude Code with the request for a plain Deployment and Service](../../images/tutorials/agent-apply-manifest-1-prompt.jpg)

3. Wait for the agent. It applies the manifest and waits for the pods and the
   hostname.

   ![Claude Code reports both pods as Ready and polls the hostname until the certificate is issued](../../images/tutorials/agent-apply-manifest-2-waiting.jpg)

4. Read the manifest that the agent applied.

   ![The Service in the applied manifest has the annotation service.nlb.kube-dc.com/expose-route: https](../../images/tutorials/agent-apply-manifest-3-manifest.jpg)

## Check the result

The agent applied this Service:

```yaml
apiVersion: v1
kind: Service
metadata:
  name: reels-yaml
  namespace: <organization>-<project>
  labels:
    app: reels-yaml
  annotations:
    service.nlb.kube-dc.com/expose-route: https
spec:
  type: ClusterIP
  selector:
    app: reels-yaml
  ports:
    - name: http
      port: 80
      targetPort: 80
      protocol: TCP
```

The namespace `<organization>-<project>` is your Organization name and your
Project name, joined by a hyphen.

The annotation gives the Service a hostname with a certificate through the
shared gateway, with no public IP. The hostname has the form
`<service>-<organization>-<project>.<domain>`, where `<service>` is the Service
name and `<domain>` is the domain of your installation.

![The nginx hello page opens on the HTTPS address of the Service](../../images/tutorials/agent-apply-manifest-4-page.jpg)

In this example, the agent also added a readiness probe on `/` that the
request did not ask for, and said so. Read what the agent applies before you
rely on it.

## Plan usage

The manifest sets no resources, so each pod gets the Project default. On
kube-dc.cloud, each pod got 500m CPU and 512 MiB of memory, as both request
and limit. Two replicas use 1 CPU and 1 GiB of your pool. To use less, set
`resources` in the manifest. The Service and its hostname use no public IP.

## Troubleshooting

The common problems are these:

- **The agent uses `deploy_app` instead**: for a plain manifest, say so, as in
  the request. `deploy_app` creates a Kube-DC Application, with releases and
  rollback.
- **The apply is refused**: the MCP apply tool cannot create Pods or Jobs. Use
  a Deployment or the job tools. Your Project role must allow the kinds in the
  manifest.
- **The hostname does not answer at once**: the certificate is issued after
  the Service gets its route, usually in 1 to 3 minutes.

## Clean up

To delete the Deployment and the Service, run this command:

```bash
kubectl delete deploy,svc reels-yaml
```

## Related tutorials

- [Put an app on HTTPS without a public IP](../networking/https-hostname-no-public-ip.md)
- [Deploy a Helm chart into your Project](../apps/helm-chart.md)
- [Connect Claude Code to your Project](../get-started/connect-claude-code.md)
