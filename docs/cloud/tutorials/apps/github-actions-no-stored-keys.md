---
title: Deploy from GitHub Actions with no stored keys
description: A GitHub Actions workflow deploys to Kube-DC by exchanging the OIDC token of the job for a short-lived sign-in. The repository stores no secrets.
sidebar_position: 128
wrapperClassName: tutorial-page
---

# Deploy from GitHub Actions with no stored keys

This tutorial is for a Project member who deploys from GitHub Actions. After
you read it, you can deploy to Kube-DC from a workflow without a secret stored
in GitHub.

You give the workflow `permissions: id-token: write` and sign in with a
keyless machine identity. The job asks GitHub for its OIDC token and exchanges
it for a short-lived Kube-DC sign-in. The identity accepts only one subject:
this repository, environment `production`. So the repository needs no secrets,
and its variables are only addresses and IDs. On kube-dc.cloud, the deploy run
finished in 38 seconds, and the app answered `200` over HTTPS.

## Set up the identity

Use one of these ways:

- **Console**: open **Applications**, select **Connect GitHub**, and select
  **In a GitHub Actions workflow**.
- **AI agent**: ask your agent to run the MCP tool `connect_repository`. This
  needs an Organization administrator.

Both ways create the identity `gh-<repo>-prod`, where `<repo>` is the name of
the repository. The identity is in an Organization group with the `developer`
role in your Project. They also add `.github/workflows/deploy.yml` and the
repository variables. If the platform's GitHub App is installed, the pull
request opens for you.

To set it up by hand, see
[GitHub Actions without a secret](../../machine-identities.md#github-actions-without-a-secret).

## Check the repository

These commands show the permission, the number of secrets, and the variables:

```bash
grep -n "id-token" .github/workflows/*
# 12:  id-token: write   # keyless sign-in to kube-dc
gh secret list | wc -l
# 0
gh variable list --json name -q '.[].name'
# KUBE_DC_API_SERVER  KUBE_DC_AUDIENCE  KUBE_DC_CA_CERT  KUBE_DC_CLIENT_ID
# KUBE_DC_NAMESPACE   KUBE_DC_ORGANIZATION  KUBE_DC_TOKEN_URL
```

![The workflow has id-token: write, the repository has zero secrets, and only address and ID variables](../../images/tutorials/github-actions-no-stored-keys-1-no-secrets.jpg)

The sign-in step of the workflow, in short:

```bash
gh=$(curl -fsS -H "Authorization: bearer $ACTIONS_ID_TOKEN_REQUEST_TOKEN" \
  "$ACTIONS_ID_TOKEN_REQUEST_URL&audience=$KUBE_DC_AUDIENCE" | jq -r .value)
token=$(curl -fsS "$KUBE_DC_TOKEN_URL" -d grant_type=client_credentials \
  --data-urlencode "client_id=$KUBE_DC_CLIENT_ID" \
  -d client_assertion_type=urn:ietf:params:oauth:client-assertion-type:jwt-bearer \
  --data-urlencode "client_assertion=$gh" | jq -r .access_token)
```

## Run the workflow

A push to `main` starts a deploy. To start it by hand and check the result,
run these commands:

```bash
gh workflow run deploy
R=$(gh run list -L1 --json databaseId -q ".[0].databaseId")
gh run watch $R >/dev/null; gh run view $R --json conclusion -q .conclusion
# success
curl -s -o /dev/null -w "%{http_code}\n" https://reels-web-<organization>-<project>.<domain>
# 200
```

- `<organization>` and `<project>`: the names of your Organization and Project.
- `<domain>`: the domain of your Kube-DC installation, for example `kube-dc.cloud`.

![gh run view reports success](../../images/tutorials/github-actions-no-stored-keys-2-success.jpg)

The app uses no public IP.

![The deployed page shows Hello from Kube-DC.cloud](../../images/tutorials/github-actions-no-stored-keys-3-page.jpg)

## Why keyless sign-in is safer

Keyless sign-in has these benefits:

- **Nothing to leak**: no client secret or kubeconfig is stored in GitHub.
- **Nothing to rotate**: each token lives for minutes and can be exchanged
  once.
- **Narrow access**: only the `production` environment of this repository can
  sign in, with only the roles that its group grants. Use a second identity
  with fewer rights for pull requests.

## Related pages

- [Deploy an app from GitHub with HTTPS](deploy-from-github.md)
- [Get a preview address for every pull request](pr-previews.md)
- [Use Terraform with your kubeconfig](terraform-with-kubeconfig.md)
- [Machine identities](../../machine-identities.md)
