---
title: Run Docker inside a VM
description: For an app that needs Docker itself, run Docker inside a Kube-DC VM. Install docker.io, set the Docker MTU to the Project network value, and run the container.
sidebar_position: 110
wrapperClassName: tutorial-page
---

# Run Docker inside a VM

This tutorial is for a Project member who runs software that needs Docker
itself. After you read it, you can install Docker in an Ubuntu VM, set the
correct MTU, and run a container.

Most apps do not need this, because a container image runs directly as an app
on Kube-DC. Use a VM for Docker Compose stacks that you cannot convert yet,
vendor appliances, or tools that call `docker run`. On kube-dc.cloud, Docker
29.1.3 installed in about 35 seconds.

## Before you start

You need an Ubuntu VM in your Project. This example uses `reels-docker-vm`,
with Ubuntu 24.04, 2 vCPU, 4 GiB of memory, a 20 GiB disk, and a private
address only. See [Create an Ubuntu VM in the console](ubuntu-vm-quickstart.md).

## Install Docker

1. Open the VM, then open **Console** > **SSH terminal**. See [SSH into a VM from the browser](vm-ssh-from-browser.md).
2. Install Docker from the Ubuntu packages:

   ```bash
   sudo apt-get update -qq && sudo apt-get install -y -qq docker.io >/dev/null; docker --version
   ```

   ![The SSH terminal shows that Docker version 29.1.3 is installed](../../images/tutorials/docker-in-a-vm-1-install.jpg)

## Lower the packet size for Docker

The default MTU of Docker is 1500. The default MTU of the Project network is
1400. Without this change, downloads from inside containers can hang.

Set the Docker MTU to the value of the Project network:

```bash
echo '{"mtu": 1400}' | sudo tee /etc/docker/daemon.json && sudo systemctl restart docker
```

## Run the container

1. Run the app as a container:

   ```bash
   sudo docker run -d --name legacy -p 8080:80 nginx:1.27-alpine
   ```

2. Check the app and the container:

   ```bash
   curl -s localhost:8080 | grep -o "<title>.*</title>"
   sudo docker ps --format "{{.Names}} {{.Status}}"
   ```

The page title and the container status show:

```text
$ curl -s localhost:8080 | grep -o "<title>.*</title>"
<title>Welcome to nginx!</title>
$ sudo docker ps --format "{{.Names}} {{.Status}}"
legacy Up 2 minutes
```

![curl returns the title Welcome to nginx! and docker ps shows the container legacy as Up](../../images/tutorials/docker-in-a-vm-2-running.jpg)

To reach the app from outside the VM, expose the port. For a web app, use a
hostname through the HTTPS gateway. For another port, use a `LoadBalancer`
Service. See [Open a non-HTTP port on a public address](../networking/load-balancer-tcp-port.md).

## Resources used from your plan

The Docker setup uses the CPU, memory, and disk of the VM. The containers
inside the VM share what the VM has. Nothing else in your pool changes.

## Troubleshooting

The following problems can occur:

- **`docker pull`, `git clone`, or `apt-get` inside a container hangs, while `curl` on the VM works**: the MTU is wrong. Set it as in [Lower the packet size for Docker](#lower-the-packet-size-for-docker). If your network differs, use the value that `ip link show` reports.
- **`permission denied` on the Docker socket**: use `sudo`, or add your user to the `docker` group and sign in again.
- **The disk fills up**: images and containers are stored on the root disk of the VM. Give the VM a bigger disk or add a data disk. See [Add and resize a VM disk without downtime](vm-disk-add-resize.md).

## Related tutorials

- [Bring your own VM image](bring-your-own-vm-image.md)
- [Connect a VM to a managed database over the private network](../networking/vm-db-private-network.md)
- [Open the VNC console of a VM](vm-vnc-console.md)
