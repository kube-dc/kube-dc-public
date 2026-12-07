---
title: Give a teammate a role in one Project
description: Create an Organization group that grants a role in one Project, create a user, and assign the group. The teammate signs in and sees only that Project.
sidebar_position: 56
wrapperClassName: tutorial-page
---

# Give a teammate a role in one Project

This tutorial is for an Organization administrator. After you read it, you can
give a teammate access to one Project and keep the Organization settings closed
to them.

You create an Organization group that grants a role in the Project, create the
user, and assign the group to the user. All three tasks are in the Organization
area of the Kube-DC console.

## Before you start

You need the following:

- Organization administrator access.
- An existing Project.

## Create the group

1. In the console, open your Organization and go to **Groups**.
2. Click **Create group**.
3. Enter a **Group name**, for example `reels-developers`.
4. Enter a **Display name**.
5. Under **Project access 1**, select the Project. The roles of that Project show under it: `admin`, `developer`, `project-manager`, and `user`.
6. Select `developer`.

   ![The Create organization group dialog with the group name reels-developers, the display name Reels developers, a Project, and the developer role selected](../../images/tutorials/invite-teammate-project-role-1-group.jpg)

7. Optional: to grant roles in more Projects with the same group, click **Add project access**.
8. Click **Create group**.

## Create the user

1. Go to **Users** and click **Create user**.
2. Enter the **Username**, **Email**, **First name**, and **Last name**.
3. Enter an **Initial password**. The dialog says that the initial password must meet the password policy.
4. Keep **Organization access** on **Member**.
5. Keep **Account enabled** selected.

   ![The Create user dialog with the username reels-teammate, an email, a first and last name, a masked initial password, Organization access Member, and Account enabled](../../images/tutorials/invite-teammate-project-role-2-create-user.jpg)

6. Click **Create user**. The user shows in the **Members** list.

## Assign the group

1. In the row of the user, open the actions menu and click **Manage groups**.
2. Select your group.
3. Click **Save groups**.

   ![The Manage groups dialog for the user with the Reels developers group selected](../../images/tutorials/invite-teammate-project-role-3-manage-groups.jpg)

The row of the user shows the group under **Project groups**.

![The Users list filtered to the user shows the Project group reels-developers and the status Active](../../images/tutorials/invite-teammate-project-role-4-user-row.jpg)

Give your teammate the Organization name, the username, and the initial
password. They sign in to the Organization on the console.

## Check the teammate's view

After the sign-in, the teammate sees the following:

- The teammate lands in the Project overview. The Project selector lists only that Project.

  ![The view of the teammate after sign-in shows the Project overview](../../images/tutorials/invite-teammate-project-role-5-teammate-project.jpg)

- The Organization area shows **Organization administrator access required**.

  ![The Organization area shows Organization administrator access required, with a Back to project button](../../images/tutorials/invite-teammate-project-role-6-organization-closed.jpg)

On kube-dc.cloud, the console did not ask the user to change the initial
password at the first sign-in.

Users and groups use no CPU, memory, or storage from your plan.

## Troubleshooting

The following problems can occur:

- **The teammate sees no change after you edit their groups**: the dialog says that membership changes apply when their session refreshes. Ask them to sign out and sign in again.
- **Create user fails on the password**: the initial password must meet the password policy. Try a longer password with mixed characters.
- **You need to remove the access**: clear the group in **Manage groups**. Or use **Delete user** in the actions menu of the row and type the username to confirm. When you delete a group, all its members lose the Project permissions that it granted.
- **The teammate needs to manage the Organization too**: set **Organization access** to **Organization administrator** instead of **Member**.

## Related tutorials

- [Namespaces and Projects](namespaces-and-projects.md)
- [Give an agent read-only access](../ai-agents/agent-read-only-mode.md)
- [Team management](../../team-management.md)
