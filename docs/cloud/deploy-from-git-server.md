# Deploy from GitLab, Gitea or another Git server

Where your provider offers it, the platform builds a repository on any Git
server (GitLab, Gitea, Forgejo, or any server you can clone from over HTTPS or
SSH) on every push to one branch, and deploys it as an
[Application](applications.md). Nothing is added to your repository and no CI
is needed. For a GitHub repository, see
[Deploy from GitHub](deploy-from-github.md) for pull request previews.

You need:

- an installation that offers Git sources (see
  [Check that your installation offers it](#check-that-your-installation-offers-it));
- the developer role in the Project;
- a [managed registry](managed-services-registry.md) in the Project for the
  built images;
- for a private repository, a read-only credential: a deploy key the platform
  creates for you (SSH), or an access token with read access (HTTPS).

## Create the app in the console

1. Open your Project, then **Applications**, and click **New application**.
2. Choose **From a Git repository (GitLab, Gitea, any server)**.
3. Enter the repository's clone address without credentials:
   `https://gitlab.com/group/project.git`, or
   `git@gitlab.com:group/project.git` for SSH. Then the branch, a name, the
   port your app listens on, and the managed registry. The branch cannot be
   changed later.
4. Click **Create app**, then connect the repository:
   - **Sign in with GitLab** is available for HTTPS repositories on
     GitLab servers registered by your provider. A Maintainer of the
     GitLab project signs in once. The platform creates a read-only
     deploy token and, where offered, a webhook. Use **Sign in again** to
     renew access before the displayed expiry date.
   - **Public repository** (HTTPS): read without credentials.
   - **Access token** (HTTPS): a read-only token, such as a GitLab project
     access token with the `read_repository` scope. For a GitLab token any
     user name works, for example `oauth2`. The token is sent once to the
     platform's secret store and never shown again.
   - **A deploy key** (SSH): the platform creates an SSH key. Add the public
     key it shows to the repository as a **read-only deploy key** (GitLab:
     **Settings → Repository → Deploy keys**; Gitea and Forgejo:
     **Settings → Deploy keys**), then click **Verify**. A server that needs
     its SSH host key: paste the key as the Git host publishes it.
5. The first build starts within a minute. The app's page shows the build
   and, when it is live, its HTTPS address.

You can change or remove the connection later in the app's **Settings** tab,
under **Repository**. **Disconnect** stops new builds; the running version
keeps serving.

## Builds on push

The platform checks the branch about every ten minutes and builds the latest
commit when it changes.
How it builds is the same as for GitHub: your Dockerfile when the commit has
one, else Railpack, which detects the language. With Railpack the app must
listen on the port in the `PORT` environment variable.

### A push webhook, for builds at once

Skip this step if you used **Sign in with GitLab**. The platform manages
that webhook. For any other connection, open **Settings → Repository**
if your provider offers push webhooks.

1. Copy the **Push webhook** URL,
   `https://backend.<your provider's domain>/git/webhook/<namespace>/<app>`.
2. Click **Create a secret**. It is shown once: copy it now. **Replace the
   secret** makes a new one and stops the old one.
3. On the Git server, add a webhook for push events:
   - GitLab: **Settings → Webhooks**, the URL, the secret as **Secret token**,
     trigger **Push events**.
   - Gitea and Forgejo: **Settings → Webhooks → Add webhook → Gitea** (or
     Forgejo), the URL, content type `application/json`, the secret as
     **Secret**, trigger **Push events**.

A delivery only asks the platform to look at the branch now: it still reads
the latest commit itself, so the webhook cannot choose what gets built.
Without a webhook, the next scheduled check picks up changes.

## With kubectl or an AI app

The Application manifest has a `source.git` in place of `source.github`:

```yaml
apiVersion: apps.kube-dc.com/v1alpha1
kind: Application
metadata:
  name: hello
  namespace: myorg-myproject
spec:
  source:
    git:
      method: https          # or ssh
      server: gitlab.com
      repository: group/project   # the path on the server, without .git
      branch: main
      # contextDir: services/web  # optional: build from a directory
  image:
    registry:
      managedService: { name: registry }
  run:
    port: 8080
```

| Field | Value |
|-------|-------|
| `source.git.method` | `https` or `ssh` |
| `source.git.server` | the Git host's DNS name |
| `source.git.repository` | the repository's path on the server, without `.git` |
| `source.git.branch` | the branch whose pushes are built; cannot change |
| `source.git.contextDir` | optional: a directory of the repository to build from |

With Git sources enabled, the Application shows `RepositoryNotConnected`
until you connect it in the console (step 4 above). If Git sources are
disabled, the Application reports `UnsupportedField`.

From an AI app connected to the [hosted MCP server](ai-ide-integration.md),
ask for it in words, for example: *"Deploy
https://gitlab.com/group/project, branch main, into the project dev with its
managed registry."* `deploy_app` connects a public repository anonymously; for
an SSH address it returns the deploy key to add, then verifies it. A token is
never passed to an AI app: enter it in the console.

## Check that your installation offers it

`GET https://backend.<your provider's domain>/api/platform/info` requires
no sign-in. Look for both `applications.gitSources: true` and
`githubApp.builds: true`. If either is missing, build the image in your own
CI and [deploy the image](applications.md). The hosted MCP server also
requires the provider to enable the console API. Push webhooks require
`applications.gitWebhooks: true`.

## Optional GitLab features

When you use **Sign in with GitLab**, the **Repository** panel offers
**Commit statuses**. Turn this on to report builds on commits and merge
requests. Follow the console instructions for a separate project access
token and enter it only in the console. Use **Turn off** to stop reporting.

For merge request previews, connect with **Sign in with GitLab**. Your
provider must enable webhooks (`applications.gitWebhooks: true`). Set
`spec.previews.enabled: true` in the Application manifest.

```yaml
spec:
  previews:
    enabled: true
```

A preview runs in the same Kube-DC Project as the parent Application.
Leave `previews.project` unset. Use a branch in the same GitLab project
and target the Application's branch. Forks are excluded. Generic read-only
Git connections support branch builds only.

Check the Application's **Previews** condition.

- If it reports `MergeRequestsUnsupported`, verify the connection type in
  **Settings → Repository**. Ask your provider to check the repository's
  ref count and the installed coordinator version.
- If the condition is true with zero previews, check the target branch
  and whether GitLab delivered the merge request event. If you connected
  before your provider enabled webhooks, use **Sign in again** to register
  the hook. Push a commit to the merge request or open a new one.

To change the repository, server or branch, create another Application.
