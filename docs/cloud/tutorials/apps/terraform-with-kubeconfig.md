---
title: Use Terraform with your kubeconfig
description: Manage Kube-DC resources with Terraform or OpenTofu and the standard hashicorp/kubernetes provider, pointed at your Project kubeconfig.
sidebar_position: 131
wrapperClassName: tutorial-page
---

# Use Terraform with your kubeconfig

This tutorial is for a Project member who manages infrastructure as code.
After you read it, you can create and destroy resources in your Project with
Terraform or OpenTofu.

You use the standard `hashicorp/kubernetes` provider and point `config_path`
at your Project kubeconfig. Every plan runs with your Project permissions. On
kube-dc.cloud, with OpenTofu 1.10.7, `apply` added a Deployment and a Service
published over HTTPS in about 25 seconds. The app answered on its address, and
`destroy` removed both.

## Before you start

You need the following:

- Terraform or OpenTofu.
- Your Project kubeconfig. In the Project console, it is at `~/.kube/config`.
  On your computer, download it from the console.
- The namespace of your Project: `<organization>-<project>`.

## Write main.tf

This `main.tf` creates a Deployment and a Service with the HTTPS annotation:

```hcl
provider "kubernetes" {
  config_path = "~/.kube/config"
}
locals { ns = "<organization>-<project>" }

resource "kubernetes_deployment_v1" "web" {
  metadata {
    name      = "reels-tf"
    namespace = local.ns
  }
  spec {
    selector { match_labels = { app = "reels-tf" } }
    template {
      metadata { labels = { app = "reels-tf" } }
      spec {
        container {
          name  = "web"
          image = "ghcr.io/kube-dc/reels-demo-app:<tag>"
          port { container_port = 8080 }
        }
      }
    }
  }
}

resource "kubernetes_service_v1" "web" {
  metadata {
    name      = "reels-tf"
    namespace = local.ns
    annotations = {
      "service.nlb.kube-dc.com/expose-route" = "https"
    }
  }
  spec {
    selector = { app = "reels-tf" }
    port {
      port        = 80
      target_port = 8080
    }
  }
}
```

- `<organization>-<project>`: the namespace of your Project.
- `<tag>`: the image tag that you deploy.

![main.tf with the kubernetes provider on ~/.kube/config, a Deployment, and a Service with expose-route https](../../images/tutorials/terraform-with-kubeconfig-1-main-tf.jpg)

## Apply and destroy

These commands use OpenTofu. With Terraform, replace `tofu` with `terraform`:

```bash
tofu init
tofu apply -auto-approve
# Apply complete! Resources: 2 added, 0 changed, 0 destroyed.
curl -s https://reels-tf-<organization>-<project>.<domain>
tofu destroy -auto-approve
# Destroy complete! Resources: 2 destroyed.
```

`<domain>` is the domain of your Kube-DC installation, for example
`kube-dc.cloud`. `tofu init` downloads the provider. In the Project console,
it took about 3 minutes.

![tofu apply reports Apply complete with 2 resources added](../../images/tutorials/terraform-with-kubeconfig-2-apply.jpg)

![tofu destroy reports Destroy complete with 2 resources destroyed](../../images/tutorials/terraform-with-kubeconfig-3-destroy.jpg)

## Tips

Keep these points in mind:

- **CI without a person**: use the kubeconfig of a machine identity instead of
  yours. See [Machine identities: Terraform](../../machine-identities.md#terraform).
- **Kube-DC resources**: declare VMs, Floating IPs, and Projects with
  `kubernetes_manifest`.
- **Safe state**: use a remote backend, for example an S3 bucket on Kube-DC.
- **Same rules as kubectl**: your quota and your Project role apply to every
  plan.

## Related pages

- [Deploy from GitHub Actions with no stored keys](github-actions-no-stored-keys.md)
- [Create an S3 bucket and access keys](../data-services/s3-bucket-quickstart.md)
- [Get your kubeconfig and run kubectl](../get-started/kubeconfig-and-kubectl.md)
- [Machine identities](../../machine-identities.md)
