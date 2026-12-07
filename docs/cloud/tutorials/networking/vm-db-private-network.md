---
title: Connect a VM to a managed database over the private network
description: A VM and a managed PostgreSQL in the same Project reach each other by name on the private network of the Project. Neither needs a public address.
sidebar_position: 95
wrapperClassName: tutorial-page
---

# Connect a VM to a managed database over the private network

This tutorial is for a Project member who runs a VM and a managed database.
After you read it, you can connect the VM to the database without a public
address.

Every Project has its own private network. The VM gets a private address on
it. The host name of the managed database resolves to a private address there
too, so the VM connects to it directly. On kube-dc.cloud, the database host
resolved to a private address from inside the VM, and port 5432 accepted the
connection.

## Before you start

You need the following:

- A VM in your Project. This example uses `reels-net-vm`: Ubuntu 24.04,
  2 vCPU, 4 GiB of memory, a 20 GiB disk, and only a private address. See
  [Create an Ubuntu VM in the console](../virtual-machines/ubuntu-vm-quickstart.md).
- A managed database in the same Project. This example uses `reels-net-db`
  with the plan `postgresql-development`. See
  [Create a managed PostgreSQL database in the console](../data-services/managed-postgresql-console.md).
- The host of the database. Find it in **Managed services**, on the page of
  the service, or in its credentials Secret.

In this example, the host is the read-write endpoint of the database, on port
5432. Its name has this form:

```text
kdc-pg-v1-<id>-rw.<organization>-<project>.svc
```

- `<id>`: the generated part of the service name.
- `<organization>` and `<project>`: the names of your Organization and Project.

## Check the database and the VM

1. Open **Managed services** in your Project. The database `reels-net-db` is
   Ready.

   ![Managed services lists reels-net-db with PostgreSQL 17.11 as Ready](../../images/tutorials/vm-db-private-network-1-database.jpg)

2. Open the VM. It runs and has only a private address.

   ![The VM reels-net-vm is Running with the private address 10.2.0.172](../../images/tutorials/vm-db-private-network-2-vm.jpg)

## Test the connection from the VM

1. Open the VM, then the **Console** tab, then **SSH terminal**. The terminal
   signs in as `ubuntu` with no key on your computer. See
   [SSH into a VM from the browser](../virtual-machines/vm-ssh-from-browser.md).
2. Put the database host in a variable:

   ```bash
   H=<database-host>
   ```

   `<database-host>` is the host of the database from the Secret or the
   console.

3. Show the address of the VM, resolve the database host, and test its port:

   ```bash
   hostname -I | cut -d" " -f1
   getent hosts $H | cut -c1-30
   nc -zv $H 5432 2>&1 | grep -o "5432.*"
   ```

The VM has a private address, the host resolves to a private address, and the
port accepts the connection:

```text
ubuntu@reels-net-vm:~$ hostname -I | cut -d" " -f1
10.2.0.172
ubuntu@reels-net-vm:~$ getent hosts $H | cut -c1-30
10.101.63.191   kdc-pg-v1-189c
ubuntu@reels-net-vm:~$ nc -zv $H 5432 2>&1 | grep -o "5432.*"
5432 port [tcp/postgresql] succeeded!
```

![In the VM, the address is 10.2.0.172, the database host resolves to 10.101.63.191, and port 5432 succeeds](../../images/tutorials/vm-db-private-network-3-connected.jpg)

## Use the database from the VM

To use the database, install a client in the VM:

```bash
sudo apt install postgresql-client
```

Then connect with the user and the password from the credentials Secret of the
database.

## Resource use

The VM and the database each use CPU, memory, and storage from your pool. The
private network is part of the Project. It needs no public IPv4, and
kube-dc.cloud has no traffic charges.

## Troubleshooting

Use these checks when the VM cannot reach the database:

- **The host name does not resolve**: the VM and the database must be in the
  same Project. The host must be the full name,
  `<service>.<organization>-<project>.svc`.
- **The port does not answer**: wait until the database is **Ready**. By
  default, a firewall inside the VM does not block outgoing connections.
- **You need the database from another Project**: Projects have separate
  networks. Expose the database explicitly, or run the VM in the Project of
  the database.

## Clean up

To delete the example, do these steps:

1. Delete the VM: open **Virtual machines**, open the VM, and delete it with
   **Delete associated disks**.
2. Delete the database: open **Managed services**, open the service, and
   delete it.

## Related pages

- [SSH into a VM from the browser](../virtual-machines/vm-ssh-from-browser.md)
- [Create a managed PostgreSQL database in the console](../data-services/managed-postgresql-console.md)
- [Your Project is its own network](project-own-network.md)
- [Private networking](../../private-networking.md)
