# Configure capacity and payment reviews

Use this guide if you manage a Stripe installation that offers the two
[PAYG signup options](../cloud/billing-usage.md#choose-your-starting-capacity).
Both the API and the console must support `capacity-v1`. Standard installations
keep their existing offer unless you explicitly enable this profile.

## Prepare a test installation

1. Complete [paid self-service setup](payg-installation-profile.md#offer-paid-self-service-signup)
   in Stripe test mode. Pin a published billable EUR rate card. Verify that
   the manager has the `dev-pool`, `pro-pool`, and `scale-pool` defaults.
   Check the Stripe account, installation UID, webhook, and billing export mode.
2. Restrict access to the platform namespace. Only the backend service account
   and authorized operators should be able to modify the admission ledger.
   Treat it as sensitive billing data. Back it up with the corresponding key.
3. In the backend namespace, provision a Secret named `payg-admission-key` with
   a randomly generated `hmac-key` of at least 32 bytes. Keep the key stable
   and separate for each installation and payment mode. Keep it out of Git.
4. Create the following ConfigMap **once** in the same namespace. Keep its
   mutable state outside GitOps reconciliation. Never initialize over an
   existing or missing production ledger. Restore the matching backup if lost.

   ```yaml
   apiVersion: v1
   kind: ConfigMap
   metadata:
     name: payg-admission-v1
   data:
     ramBudgetGiB: "0"
     trialBudgetGiB: "0"
     state: '{"version":1,"organizations":{},"identities":{},"reviews":{}}'
   ```

5. Set the following Helm values for the test profile. Keep the matching
   published rate card and the rest of the paid setup in the same release.

   ```yaml
   billing:
     provider: stripe
     payg:
       enabled: true
     policy:
       selfService:
         enabled: true
         collectionMode: billable
         requireCardValidation: true
         trialDays: 7
         guardedSignup: true
         admissionSecretName: payg-admission-key
         earlyCollection: true
   ```

6. Verify the API and worker have the same key reference. Set both budgets
   after checking schedulable headroom on each VM host. Include pending VMs,
   platform overhead, existing customers, and space for failover. For an
   isolated test with 40 GiB available for new accounts, set `ramBudgetGiB`
   to `"40"` and `trialBudgetGiB` to `"16"`. This allows two 8 GiB trials and
   leaves 24 GiB for one prepaid signup. These are aggregate admission limits.
   They don't reserve physical nodes or guarantee placement.
7. Test both options, cancellation, stale terms, a repeated mailbox, a shared
   card, insufficient capacity, concurrent signups, failed authentication,
   a lost payment response, and an invoice smaller than the credit. Confirm
   the agreed quotas, effective UTC hour, single payment, remaining credit,
   and next invoice in Stripe test mode before requesting release approval.

## Review a signup

The API checks capacity before opening Stripe and again when the customer
returns. It requests [3D Secure](https://docs.stripe.com/payments/3d-secure/authentication-flow)
for both options. The issuer can complete authentication without a visible
challenge. A successful card check doesn't guarantee future payment.
Configure [Radar rules](https://docs.stripe.com/radar/rules) in the appropriate
Stripe account. Review elevated risk and block highest risk. Verify the
effect on other products before changing account-wide rules.

1. Inspect `data.state` on `payg-admission-v1` in the backend namespace.
   Match the Organization UID and name under `reviews` to the support request.
   A preflight rejection makes no reservation. Check both budgets first.
2. Review the reasons. A repeated trial or incomplete identity needs a
   human decision. Gmail aliases share a mailbox after dot and plus-tag
   normalization. The backend checks existing Organization contacts and
   stores keyed digests for verified signups. It doesn't import historical
   card fingerprints. A shared card or address alone doesn't prove abuse.
3. Check Stripe for an open review, dispute, refund, or conflicting payment.
   Resolve it before approval. An open Stripe review, highest risk, exhausted
   capacity, or an earlier reservation blocks a new enrollment.
4. For a justified exception, copy the exact `approval` value from the review
   to the separate ConfigMap data key `approve-ORG_UID`. Replace `ORG_UID`
   with the immutable Organization UID. Use a resource-version-checked edit.
   Don't change `state` to approve a request.
5. Ask the same administrator to retry confirmation of the original session
   within 24 hours of its creation. Remove the exception after review. If
   verification expires, reconcile any hold before starting another checkout.

A successful admission records a reservation under `organizations` by UID.
Trial conversions keep the 4 vCPU, 8 GiB RAM, 60 GiB disk, and one IPv4 limit.
Prepaid customers receive 8 vCPU, 24 GiB RAM, 160 GiB disk, and one IPv4.
For established customers, check paid invoices, disputes, and placement first.
Use the admin billing policy preview and a superadmin-approved policy revision
for increases up to 70 vCPU, 128 GiB RAM, and 600 GiB disk. Review each
additional public IPv4 address separately. The signup API never grants this
tier. Account for extra capacity outside the signup budget.

## Review the first €10 payment

With `earlyCollection` enabled, the worker checks every 15 minutes. It
considers only explicitly accepted, converted trial accounts on the original
enforced paid revision. It uses observed, priced usage from the current UTC
month and excludes free trial intervals. It skips the final 24 hours of the
month. A nomination alone cannot charge a card.

1. Locate `organizations[ORG_UID].advanceReview` in the private ledger.
   Check the observed subtotal, rates, free-hour adjustments, current card,
   payer, and approval day. Confirm the customer has no invoices or outstanding
   balance and has accepted the one-time €10 payment.
2. To approve, copy the exact nomination's `approval` value to the ConfigMap
   data key `collect-ORG_UID` using the actual UID. To decline, leave it unset.
   Approval expires at UTC midnight and is specific to the payment method.
3. Check for `advance.submitted` and `firstCredit.receipt` after the next
   pass. Remove the approval key. If the receipt is missing, reconcile the
   existing PaymentIntent in Stripe. Never initiate another payment to retry it.

## Reconcile payments and pause admission

For prepaid checkout, Stripe [holds the authorization](https://docs.stripe.com/payments/place-a-hold-on-a-payment-method)
until admission. The backend captures €20 before enrollment and records
`prepaidCredit.receipt`. Both advances use a negative EUR
[customer invoice balance adjustment](https://docs.stripe.com/billing/customer/balance).
Keep each Stripe customer dedicated to this payer. Confirm the credit reaches
the next eligible invoice and any excess carries forward. The statement
remains the full usage amount.

- If a payment succeeds but activation stops, retry confirmation with the
  same session. Check the existing PaymentIntent and balance transaction
  before any manual repair. After 20 hours of uncertainty the backend limits
  credit recovery to read-back. See [Stripe idempotent requests](https://docs.stripe.com/api/idempotent_requests).
- For a decline, authentication requirement, refund, or dispute, check both
  payment and remaining credit with finance. Reconcile any adjustment and
  outstanding invoice separately. Don't erase the transaction history.
- Set both budgets to zero to pause admission. Turn off `earlyCollection`
  to stop the worker after reconciling pending payments. Keep the ledger and
  key for accepted sessions. Disabling the signup profile restores the standard
  offer, so use the budgets for an admission pause.
- Reservations stay counted after cancellation. Check that the policy and
  workloads have been retired and no financial work remains before an operator
  sets the reservation's `ram` to zero in a version-checked maintenance edit.
  Preserve the operation, identity digests, and receipts. Monitor ledger size
  and migrate before its 800,000-byte write cutoff. Limit retention and access
  under your organization's billing data policy.
