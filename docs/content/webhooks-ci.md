# Webhooks

Receive provider events, such as payment or bot updates, on an HTTP service running on your computer.

## Receive a webhook locally

Start your webhook handler, reserve a stable name (for example `my-webhook`) on the **Domains** screen, then start a tunnel from the app with that reserved subdomain.

Give the provider the **actual HTTPS URL from the tunnel card plus your handler path**, for example `https://YOUR-ASSIGNED-HOST/webhooks/provider`.

The tunnel forwards to your app; it does not check the provider's signature. Your handler should verify it with the provider's secret and the original request body.

## Test before enabling provider events

Send a request to a route your app implements:

~~~sh
curl -i -X POST https://YOUR-ASSIGNED-HOST/webhooks/provider \
  -H "Content-Type: application/json" \
  -d '{"event":"local-test"}'
~~~

A handler that verifies signatures should reject this unsigned test. Use the provider's test-event tool for a signed end-to-end check.

Watch the app's **Inspector** screen and confirm the method, path, content type and response status before you look for a delivery problem on the provider's side.

## Replay and stable URLs

Choose **Replay** on a captured request while you work on the handler. A replayed POST runs your handler again, and stored bodies over 64 KiB are cut short.

A [reserved subdomain](/docs/reserved-subdomains) stays the same across restarts, although the tunnel still has to be running. Without one, update the provider whenever the address changes.

HTTP Basic Auth can block providers that cannot send those credentials. Verify webhook signatures in your application instead.

## CI and servers

trqsh runs through the desktop app. Running tunnels from a CI job or a headless server is not supported on the hosted service.
