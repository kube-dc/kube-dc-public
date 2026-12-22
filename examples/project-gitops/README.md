# Two Project GitOps exercise

Use an installation with Project GitOps enabled for the two example Projects. Copy `org/` to a test repository and change the repository and Project namespaces in `drafts.yaml`. Keep that file outside both folders.

Choose the Project A example before connecting.

- On a site with the default alpha profile, use the contents of [stateless](stateless/) as the entire `org/projectA` directory. This gives you a ConfigMap, a one-replica Deployment and an internal Service. Review the image source and resource costs before activating. Omit `--applications` during validation.
- On a site that has qualified the image Application profile, use [org/projectA](org/projectA/) as supplied. Keep the two examples separate. An Application owns its own generated Deployment and Service.

1. With the matching validator installed, run the two commands below from this directory. Expect `payments-web` and `report-settings`.
2. Create the payments sync in the console using the first document as a guide. Apply just the second document for reports with its own Project context. An admin must connect each sync, review its preview and activate it.
3. As a Git-only contributor, change `currency: EUR` to `currency: USD` in `org/projectB/settings.yaml`. Rerun validation. Open a pull request containing only that file. Have a reviewer verify the diff and merge it. No cloud login, Kubernetes token or GitHub write grant to the platform is needed for this step.
4. As a reader, compare the two syncs. Reports should show the new applied and healthy revision. Payments should keep its old applied revision and object UID. A new checked revision alone is expected.
5. Revert the change through a second pull request. After the exercise, pause and disconnect both syncs. Explicitly review and remove any resources you no longer want to pay for.

```bash
project-gitops validate --namespace acme-payments --applications org/projectA
project-gitops validate --namespace acme-reports org/projectB
kubectl -n acme-reports get projectsyncs.gitops.kube-dc.com reports -o yaml
kubectl -n acme-payments get projectsyncs.gitops.kube-dc.com payments -o yaml
```
