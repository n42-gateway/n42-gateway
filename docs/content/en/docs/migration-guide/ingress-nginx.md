---
title: "Migrating from ingress-nginx"
linkTitle: "From ingress-nginx"
weight: 1
description: >
  Guide for migrating from kubernetes/ingress-nginx to N42 Gateway.
---

[kubernetes/ingress-nginx](https://github.com/kubernetes/ingress-nginx) is an nginx-based ingress controller, while N42 Gateway is an HAProxy-based ingress controller. With kubernetes/ingress-nginx retired, many clusters need a new controller. This is not a rename or a drop-in replacement: Kubernetes Ingress resources and TLS secrets carry over, but controller class names, annotations, ConfigMap settings and some routing behavior need to be translated.

This guide describes how to plan and execute that translation with a side-by-side deployment or a maintenance-window cutover. It targets N42 Gateway v0.17 and newer, which supports Kubernetes 1.21 and newer. If you are migrating from HAProxy Ingress instead, see the [HAProxy Ingress migration guide]({{% relref "/docs/migration-guide" %}}).

## Before you start

### What carries over

* Standard Kubernetes Ingress v1 resources: `spec.rules`, `spec.tls`, `spec.defaultBackend` and `pathType`.
* TLS certificates stored in Kubernetes Secrets with `tls.crt` and `tls.key`.
* Exposure models such as a `LoadBalancer` Service or a `DaemonSet` using host ports.
* Gateway API is also supported by N42 Gateway, so it can be part of a later migration, but this guide focuses on Ingress resources.

### What changes

* **Routing engine:** nginx is replaced by HAProxy. Request/response behavior, buffering, load balancing, health checks and timeout defaults differ.
* **Annotations:** ingress-nginx uses the `nginx.ingress.kubernetes.io/` prefix. N42 Gateway uses `n42-gateway.github.io/` by default (with `haproxy-ingress.github.io/` and `ingress.kubernetes.io/` as legacy compatibility prefixes). See [Configuration keys]({{% relref "/docs/configuration/keys" %}}).
* **Annotation semantics:** Several keys have the same or similar names, but their accepted syntax, scope or accepted values differ. Do not migrate by only changing the annotation prefix.
* **Ingress class:** ingress-nginx commonly uses `nginx` as its class name; N42 Gateway defaults to `n42` and an IngressClass controller name of `n42-gateway.github.io/controller`.
* **Configuration:** ingress-nginx ConfigMap options and nginx snippets are replaced by N42 Gateway configuration keys and, where unavoidable, HAProxy configuration snippets.

### Inventory and backups

Before changing the cluster, capture the existing configuration and list every ingress-nginx annotation and ConfigMap setting in use. Replace `ingress-nginx` below with the namespace where ingress-nginx is installed (its controller ConfigMap is commonly named `ingress-nginx-controller`).

```bash
kubectl get ingress -A -o yaml > ingress-backup.yaml
kubectl get ingressclass -o yaml > ingressclass-backup.yaml
kubectl -n ingress-nginx get configmap ingress-nginx-controller -o yaml > ingress-nginx-config-backup.yaml
kubectl -n ingress-nginx get service -o yaml > ingress-nginx-service-backup.yaml

kubectl get ingress -A -o yaml | grep -E 'nginx\.ingress\.kubernetes\.io/' | sort -u
kubectl get ingress -A -o jsonpath='{range .items[*]}{.metadata.namespace}/{.metadata.name}{"\n"}{end}'
```

Also check for controller command-line options in the ingress-nginx Deployment or Helm values, and for resources that do not use an explicit class. Keep the backups until the migration has been validated and the rollback window has closed.

Some questions to answer during inventory:

* Which annotations are actually used, and which are only inherited from old templates?
* Are there `configuration-snippet`, `server-snippet`, `http-snippet` or `stream-snippet` settings containing nginx directives?
* Are there TCP Services ConfigMaps, UDP Services, a default backend, SSL passthrough, mTLS, canary rules, or custom error pages?
* Which TLS secrets are used, including a default certificate passed with `--default-ssl-certificate`?
* Does anything rely on nginx features that N42 Gateway does not implement, such as UDP proxying or response compression, or on the different `rewrite-target` capture syntax?

### Prerequisites

* A supported Kubernetes version and a working N42 Gateway installation. Follow the [Getting Started guide]({{% relref "/docs/getting-started" %}}) for the Helm repository, values file and installation command.
* A plan for the data plane. Changing an Ingress class tells the controller which resources belong to it, but clients also need to reach the new HAProxy Service, node ports or fronting load balancer.
* A DNS/LoadBalancer cutover and rollback plan. If using side-by-side controllers, provision a second Service/LoadBalancer or use a hostname that can be pointed at the new controller for validation.
* A staging environment or a small set of non-critical Ingress resources for the first migrated routes.

## Choosing a migration strategy

### Side-by-side migration (recommended)

Run ingress-nginx and N42 Gateway at the same time with different ingress classes and different data-plane endpoints. Prepare translated N42 Gateway manifests on a small set of Ingress resources, point test traffic (for example through `/etc/hosts` or a dedicated DNS record) at N42 Gateway, and then move production traffic and the remaining resources in batches.

To avoid an outage, keep the ingress-nginx resources serving until the N42 Gateway data plane is reachable. Changing the class of an Ingress that is still serving through ingress-nginx removes it from ingress-nginx immediately; if DNS still points at the old load balancer, requests can return 404. For zero-downtime cutover, either:

* Create parallel N42 Gateway Ingress resources (same hosts, paths, TLS secrets and backends, with N42 Gateway annotations and class `n42`) while leaving the ingress-nginx copies untouched, then move DNS/LoadBalancer traffic per host and delete the old copies afterwards. If using external-dns, beware that two controllers publishing status for the same hostname can compete; manage DNS manually or suppress one source during the transition.
* Or combine a class change with the data-plane switch during a maintenance window.

Keeping original ingress-nginx manifests and annotations untouched is also the simplest rollback path. With default prefix settings, N42 Gateway ignores `nginx.ingress.kubernetes.io/*` annotations, and ingress-nginx ignores `n42-gateway.github.io/*` annotations, so each controller only reads its own configuration.

### Maintenance-window cutover

For simple clusters or environments where running two controllers is not practical, install N42 Gateway while ingress-nginx is scaled down or after stopping external traffic, update the resources, then switch traffic to N42 Gateway and test. This is faster but extends the outage window if a problem is found.

## Migrating the controller and Ingress class

N42 Gateway selects Ingress resources in one of these ways:

* `kubernetes.io/ingress.class` annotation with the value configured by `--ingress-class` (default `n42`).
* `spec.ingressClassName` referencing an IngressClass whose `spec.controller` is `n42-gateway.github.io/controller` (customizable with `--controller-class` or `--full-controller-name`).
* With `--watch-ingress-without-class`, also Ingress resources that declare neither a class annotation nor an `ingressClassName`.

By default N42 Gateway does not watch unclassified Ingress resources. ingress-nginx may have been configured to watch all Ingress resources or to use the class `nginx`. During a side-by-side migration, use a distinct class (`n42` by default) for N42 Gateway and only move Ingress resources when their N42 Gateway copies are ready.

Enable the IngressClass resource in the N42 Gateway Helm values (see [Getting Started]({{% relref "/docs/getting-started" %}})) and then set the class on migrated Ingress resources. For example:

```yaml
apiVersion: networking.k8s.io/v1
kind: Ingress
metadata:
  name: app
  annotations:
    # Optional if ingressClassName is used; do not set conflicting values.
    kubernetes.io/ingress.class: n42
spec:
  ingressClassName: n42
  # ... rules and tls remain unchanged
```

If both the class annotation and `ingressClassName` are set and disagree, N42 Gateway uses the annotation value by default and logs the conflict. Set `--ingress-class-precedence=true` if the IngressClass field should win instead. See [Ingress Class command-line options]({{% relref "/docs/configuration/command-line#ingress-class" %}}).

Do not try to repoint ingress-nginx's existing `nginx` IngressClass at N42 Gateway: `IngressClass.spec.controller` is immutable in Kubernetes. Let the N42 Gateway chart manage a new IngressClass (or create one with `controller: n42-gateway.github.io/controller`) and update `ingressClassName` on migrated resources. Avoid `--watch-ingress-without-class` until all Ingress resources are intended to be served by N42 Gateway, otherwise N42 Gateway may claim resources still owned by ingress-nginx. `--configuration-class` can add an additional class to N42 Gateway's configuration read-only; it is useful for testing an existing class, but it does not translate ingress-nginx annotations, move traffic or replace the class cutover, so parallel translated resources are still required.

## Migrating annotations

Move annotations to the `n42-gateway.github.io/` prefix and translate their names and values. The default `--annotations-prefix` list does not include `nginx.ingress.kubernetes.io`, so existing ingress-nginx annotations are not interpreted as N42 Gateway configuration. Adding `nginx.ingress.kubernetes.io` to `--annotations-prefix` is also not sufficient because many keys use different names or semantics, and unknown keys are ignored by the controller.

The table below maps commonly used ingress-nginx settings. Always confirm the exact key, scope and default value in [Configuration keys]({{% relref "/docs/configuration/keys" %}}).

| ingress-nginx annotation or setting | N42 Gateway equivalent | Notes |
|-------------------------------------|------------------------|-------|
| `nginx.ingress.kubernetes.io/ssl-redirect` | `n42-gateway.github.io/ssl-redirect` | Boolean. N42 Gateway defaults to `true`, but it takes effect only when TLS is configured for the host (see [SSL redirect]({{% relref "/docs/configuration/keys#ssl-redirect" %}})). N42 Gateway's default redirect code is `302` (`ssl-redirect-code`, Global scope) whereas ingress-nginx defaults to `308`; set `ssl-redirect-code: "308"` in the global ConfigMap to preserve status codes. |
| `force-ssl-redirect` | No direct key; see design note | Choose based on where TLS terminates. If N42 Gateway terminates TLS, set `ssl-redirect: "true"` and add `spec.tls` (or `ssl-always-add-https: "true"` to use the default certificate). Do not use `ssl-always-add-https` merely to force redirects when TLS is offloaded outside the cluster: it makes N42 Gateway terminate TLS with the default/fake certificate and can cause redirect loops or certificate errors. For external TLS offload, review `http-passthrough` and `use-forwarded-proto` (Frontend scoped; set in the ConfigMap or via a custom `http-frontend`). |
| `rewrite-target` | `rewrite-target` | Path scoped. Semantics differ for regex paths and capture syntax; see [Rewriting paths](#rewriting-paths). |
| `use-regex` | `path-type: regex` | Set `pathType: ImplementationSpecific` on the Ingress path and annotate it with `n42-gateway.github.io/path-type: regex`. N42 Gateway regex is case-sensitive POSIX ERE and per path; ingress-nginx regex is PCRE and can affect all paths of a host. See [Rewriting paths](#rewriting-paths). |
| `app-root` | `app-root` | Host scoped. Redirects requests to `/` to the configured path with `302`. |
| `permanent-redirect`, `permanent-redirect-code`, `temporal-redirect`, `temporal-redirect-code` | `redirect-to`, `redirect-to-code` | Different names and capabilities. `redirect-to` is Path scoped and stores the target literally (nginx variables are not evaluated); `redirect-to-code` is Frontend scoped (set globally or with a custom `http-frontend`) and defaults to `302`, while `permanent-redirect` defaults to `301`. Set `redirect-to-code: "301"` (or your ingress-specific code) when migrating permanent redirects. Review [Redirect]({{% relref "/docs/configuration/keys#redirect" %}}). |
| `from-to-www-redirect` | `redirect-from` / `redirect-from-regex` | Host scoped; the redirect target is the host declared in the Ingress. `redirect-from-code` is Frontend scoped; review scopes before using per Ingress. |
| `proxy-body-size` | `proxy-body-size` | Path scoped. N42 Gateway accepts bytes or a `k`, `m`, `g` suffix and defaults to unlimited, whereas ingress-nginx defaults to `1m`. Set `1m` explicitly if you relied on the old default. |
| `proxy-connect-timeout` | `timeout-connect` | Backend scoped. Always include a time suffix in N42 Gateway (`5s`, not `5`); bare numbers are rejected/ignored, so unitless ingress-nginx seconds must be converted. Default is `5s`. |
| `proxy-read-timeout`, `proxy-send-timeout` | `timeout-server` | Backend scoped. Closest equivalent; HAProxy has no separate read/write timeout pair. Default is `50s`; review `timeout-server-fin`, `timeout-client`, `timeout-http-request` and related keys. `proxy-next-upstream*` has no dedicated keys either. |
| `backend-protocol` | `backend-protocol` | Backend scoped. Map `HTTP`/`HTTPS` to `h1`/`h1-ssl`, `GRPC`/`GRPCS` to `h2`/`h2-ssl`, and `FCGI` to `fcgi` or `fcgi-ssl` (both require `fcgi-app`). `AUTO_HTTP` has no direct equivalent; choose based on the backend port. AJP is not supported. |
| `proxy-ssl-secret`, `proxy-ssl-verify`, `proxy-ssl-verify-depth`, `proxy-ssl-ciphers`, `proxy-ssl-protocols`, `proxy-ssl-name`, `proxy-ssl-server-name` | `secure-backends`, `secure-crt-secret`, `secure-verify-ca-secret`, `secure-verify-hostname`, `secure-sni`, `ssl-ciphers-backend`, `ssl-cipher-suites-backend`, `ssl-options-backend` | Backend scoped. ingress-nginx's `proxy-ssl-secret` holds both client `tls.crt`/`tls.key` and `ca.crt`; split it into `secure-crt-secret` and `secure-verify-ca-secret`. `proxy-ssl-verify: "true"` alone does not enable verification without `secure-verify-ca-secret`; `proxy-ssl-verify-depth` has no equivalent. Use `secure-verify-hostname` and `secure-sni` for name validation and SNI; see [Secure backend]({{% relref "/docs/configuration/keys#secure-backend" %}}). |
| `load-balance` | `balance-algorithm` | Backend scoped. Use HAProxy algorithm names, for example `roundrobin` for `round_robin`; N42 Gateway defaults to `random(2)`. HAProxy has no direct equivalent for ingress-nginx `ewma` or consistent-hash/sticky modes; check the values accepted by your ingress-nginx version and load-test the replacement. Older examples may also mention `least_conn`/`ip_hash`/`sticky`; map only after checking your version. |
| `affinity: cookie`, `session-cookie-name` | `affinity: cookie`, `session-cookie-name` | Backend scoped. N42 Gateway supports cookie affinity with default cookie name `INGRESSCOOKIE`, but existing ingress-nginx cookies are not honored after cutover, so users may need one re-stick. `session-cookie-path`, `session-cookie-secure`, `session-cookie-samesite` (`Lax`/`Strict`) and expiry options are not one-to-one; N42 Gateway provides `session-cookie-domain`, `session-cookie-keywords` and `session-cookie-same-site` (boolean). See [Affinity]({{% relref "/docs/configuration/keys#affinity" %}}). |
| `service-upstream` | `service-upstream` | Backend scoped. Both switch from endpoints to the Service ClusterIP; review affinity/load-balancing behavior after the switch. |
| `server-alias` | `server-alias`, `server-alias-regex` | Host scoped. N42 Gateway also supports regex aliases with an explicit Host scope. |
| `auth-url` | `auth-url` | Path scoped. Prefer N42 Gateway's `svc://[namespace/]service:port/path` syntax for Kubernetes Services; `http://` and `https://` are also supported. nginx variables such as `$host` are not evaluated in N42 Gateway URLs. |
| `auth-method`, `auth-response-headers` | `auth-method`, `auth-headers-succeed` | Path scoped. N42 Gateway also has `auth-headers-request` and `auth-headers-fail`; all three header lists default to `*` (copy all headers), so restrict them explicitly if you need narrower behavior. There is no built-in auth response cache or nginx keepalive pool; `auth-cache-*` and `auth-keepalive*` have no direct equivalents. |
| `auth-signin`, `auth-realm`, `auth-secret` | `auth-signin`, `auth-realm`, `auth-secret` | Path scoped. `auth-signin` accepts a HAProxy log-format value, not nginx variables. N42 Gateway enables basic auth from `auth-secret` alone; `auth-type` is deprecated/ignored and digest auth is not supported. The secret expects the `auth` key with `<user>:<hash>` or `<user>::<plain>` entries; `auth-secret-type: auth-map` is not supported. Convert or rehash htpasswd contents and test logins. `auth-request-redirect` has no direct equivalent. |
| `auth-tls-secret`, `auth-tls-verify-client`, `auth-tls-error-page`, `auth-tls-pass-certificate-to-upstream` | `auth-tls-secret`, `auth-tls-verify-client`, `auth-tls-error-page`, `auth-tls-cert-header: "true"` | Host/Backend scoped. Cross-namespace CA reads are denied by default (`cross-namespace-secrets-ca`). `auth-tls-strict` defaults to `true`; certificate errors return 495/496, and `optional_no_ca` bypasses validation in N42 Gateway. Header names and encoding differ from ingress-nginx; see [Common gotchas](#common-gotchas). `auth-tls-verify-depth` and `auth-tls-match-cn` have no direct equivalents. |
| `enable-cors` | `cors-enable` | Path scoped. Set to `"true"` to enable CORS. |
| `cors-allow-origin`, `cors-allow-methods`, `cors-allow-headers`, `cors-expose-headers`, `cors-allow-credentials`, `cors-max-age` | Same names under `n42-gateway.github.io/` | Path scoped. Defaults differ: N42 Gateway has `cors-allow-credentials: false` (ingress-nginx defaults to `true`), `cors-max-age: 86400` (ingress-nginx `1728000`), and a different default allow-headers list without `Range`. N42 Gateway also has `cors-allow-origin-regex` for wildcard subdomain origins. Set values explicitly and check [CORS]({{% relref "/docs/configuration/keys#cors" %}}). |
| `limit-rps`, `limit-connections`, `limit-whitelist` | `limit-rps`, `limit-connections`, `limit-whitelist` | Backend scoped. N42 Gateway returns `429` when a limit is exceeded (ingress-nginx defaults to `503`). `limit-rps` is implemented with HAProxy `conn_rate` and counts connections per second per source IP, not HTTP requests per second like ingress-nginx; with keep-alive, many requests can share one connection. Use a `config-backend-early` snippet with HAProxy `http_req_rate` if true request-rate limiting is required. `limit-rpm`, `limit-burst-multiplier`, `limit-rate` and `limit-rate-after` have no direct N42 Gateway keys. |
| `whitelist-source-range`, `denylist-source-range` | `allowlist-source-range` (or alias `whitelist-source-range`), `denylist-source-range` | Path scoped. Prefer `allowlist-source-range`; both lists support IPv4/IPv6 CIDRs and `!` exceptions. N42 Gateway also has `allowlist-source-header` and enforcement modes (`deny`, `reject`, `silent-drop`). See [Allowlist]({{% relref "/docs/configuration/keys#allowlist" %}}). |
| `custom-headers` | `response-set-headers`, `response-add-headers` | Backend scoped, multiline `Header: value`. ingress-nginx references a separate ConfigMap; N42 Gateway header keys take literal header mappings. Request headers use `request-set-headers`/`request-add-headers`; `headers` is an alias for `request-set-headers`. |
| `x-forwarded-prefix` | `request-set-headers` | No dedicated key. Set `X-Forwarded-Prefix` to the same static value with `request-set-headers`. For a dynamically computed prefix, use a HAProxy `config-backend` snippet. |
| `ssl-passthrough` | `ssl-passthrough` (and optionally `ssl-passthrough-http-port`) | Host scoped. No global enabling flag is required in N42 Gateway. Requires a TLS-speaking backend and the same Service/port cannot be shared with HTTP backends in TCP mode. |
| `default-backend` | Ingress `spec.defaultBackend` or global `--default-backend-service` | N42 Gateway uses these as the catch-all for unmatched hosts/paths, not as an error-page backend for endpoints-less Services in the same way as ingress-nginx; test 503 and error-page behavior. |
| `configuration-snippet`, `server-snippet`, `http-snippet`, `stream-snippet` | No nginx snippet equivalent; see `config-*` keys | N42 Gateway snippets are HAProxy configuration, not nginx directives, and have different scopes: `config-frontend*`, `config-global`, `config-defaults`, `config-sections`, `config-tcp` are Global-only via the global `--configmap` ConfigMap (ignored in IngressClass parameters); `config-backend*` is Backend scope. Rewrite or remove snippets before migration. |
| `canary`, `canary-weight`, `canary-by-header`, `canary-by-header-value`, `canary-by-header-pattern`, `canary-by-cookie` | No drop-in equivalent | N42 Gateway has no separate Canary Ingress or percentage `canary-weight-total` model. Its closest feature is blue/green (`blue-green-balance`, `blue-green-mode`, `blue-green-header`, `blue-green-cookie`), which groups pods by labels within one Service and has different precedence/semantics, or Gateway API HTTPRoute weighted `backendRefs`. |
| `nginx.ingress.kubernetes.io/*` (any other key) | Check [Configuration keys]({{% relref "/docs/configuration/keys" %}}) or a custom HAProxy snippet | Unmapped annotations are ignored. Do not assume an nginx directive can be copied into a HAProxy snippet verbatim. |

### Rewriting paths

The biggest annotation trap is `rewrite-target`. ingress-nginx commonly uses a regex path and `$1`/`$2` capture references in the rewrite target. N42 Gateway regex paths use HAProxy path replacement syntax and a different capture placeholder syntax.

For example, this ingress-nginx resource:

```yaml
apiVersion: networking.k8s.io/v1
kind: Ingress
metadata:
  name: app
  annotations:
    nginx.ingress.kubernetes.io/use-regex: "true"
    nginx.ingress.kubernetes.io/rewrite-target: /$2
spec:
  ingressClassName: nginx
  rules:
  - host: app.example.com
    http:
      paths:
      - path: /api(/|$)(.*)
        pathType: ImplementationSpecific
        backend:
          service:
            name: api
            port:
              number: 8080
```

becomes:

```yaml
apiVersion: networking.k8s.io/v1
kind: Ingress
metadata:
  name: app
  annotations:
    n42-gateway.github.io/path-type: regex
    n42-gateway.github.io/rewrite-target: '/\2'
spec:
  ingressClassName: n42
  rules:
  - host: app.example.com
    http:
      paths:
      - path: /api(/|$)(.*)
        pathType: ImplementationSpecific
        backend:
          service:
            name: api
            port:
              number: 8080
```

Review every rewrite rule and test it with real paths. N42 Gateway regex is case-sensitive POSIX ERE, has an implicit `^` but no implicit `$`, and is scoped to the path; add `$` for an exact end match and rewrite PCRE-only expressions. Also verify trailing-slash and normalized-URL behavior: ingress-nginx may normalize paths or redirect trailing slashes, while N42 Gateway does not promise those redirects and its rewrite table shows edge cases such as `/abc/` requested with `/abc` returning 404. For non-regex paths, N42 Gateway replaces the matched Ingress path prefix with `rewrite-target` (removing it when the target is `/`) and appends the remaining suffix, so `/abc/x` with `rewrite-target: /y` becomes `/y/x`; see [Rewrite target]({{% relref "/docs/configuration/keys#rewrite-target" %}}).

### Translatable settings and unsupported features

Some ingress-nginx capabilities do not have an N42 Gateway configuration key. Plan for these before cutover instead of relying on nginx snippets:

* **UDP proxying:** HAProxy does not route UDP; `--udp-services-configmap` and Gateway API `UDPRoute` are unsupported.
* **nginx configuration snippets and Lua:** nginx directives, `server-snippet`, `configuration-snippet`, `auth-snippet` and custom nginx modules cannot be copied. Use the equivalent N42 Gateway key when one exists; otherwise use a small HAProxy `config-*` snippet only if you can maintain and test it. HAProxy annotation snippets are enabled by default in N42 Gateway; restrict them with `--disable-config-keywords` if Ingress authors should not be able to inject proxy configuration (global ConfigMap snippets are not affected).
* **Response compression and buffering:** N42 Gateway has no `use-gzip`/`enable-brotli` keys or nginx `proxy-buffering`, `proxy-request-buffering`, `proxy-buffer-size`, `proxy-buffers-number` or `client-body-buffer-size` equivalents. Terminate compression at the application or a CDN/fronting proxy; tune HAProxy buffers explicitly at your own risk.
* **nginx load-balancing algorithms and canary annotations:** Use the closest HAProxy `balance-algorithm` or N42 Gateway `blue-green-*` keys, or route traffic with separate Ingress/Gateway API resources. Do not assume ingress-nginx canary percentages map one-to-one.
* **Built-in ModSecurity:** ingress-nginx's ModSecurity options run inside nginx. N42 Gateway uses an external ModSecurity/Coraza SPOA agent configured with `modsecurity-endpoints`, plus the `waf: modsecurity` key. See the [ModSecurity example]({{% relref "/examples/modsecurity" %}}).
* **Custom error pages:** `custom-http-errors` does not have a direct equivalent. N42 Gateway can customise HAProxy-generated responses with `http-response-<code>` keys and can route unmatched requests with `--default-backend-service` or `spec.defaultBackend`; it does not intercept backend-generated errors. Be careful with scopes: `http-response-404` is Global scope and must be set in the global `--configmap` ConfigMap (not as an Ingress annotation), `421`/`495`/`496` are Host scope, and most other codes are Backend scope. See [HTTP Response]({{% relref "/docs/configuration/keys#http-response" %}}).
* **Gateway API:** N42 Gateway supports Gateway, HTTPRoute, TLSRoute, TCPRoute and ReferenceGrant (GRPCRoute, UDPRoute and BackendTLSPolicy are unsupported). Gateway API resources do not support annotations, but target Services can carry Backend and Path configuration keys; see [Gateway API]({{% relref "/docs/configuration/gateway-api" %}}).

## Migrating ConfigMap and command-line settings

N42 Gateway global options live in the ConfigMap passed with `--configmap` (the Helm chart creates `n42-gateway` by default). IngressClass `parameters` can point to a ConfigMap in the controller namespace for non-Global keys; Global-scope keys such as `config-frontend*`, `config-global`, `max-connections` and `ssl-redirect-code` are ignored there and must be in the global `--configmap` ConfigMap. Translate only the settings you actually use:

| ingress-nginx ConfigMap key or flag | N42 Gateway equivalent | Notes |
|-------------------------------------|------------------------|-------|
| `--ingress-class`, `--watch-namespace`, `--watch-ingress-without-class` | Same command-line options | N42 Gateway's default class is `n42`; `--watch-ingress-without-class` is off by default. N42 Gateway supports all namespaces or one namespace via `--watch-namespace`; ingress-nginx namespace label selectors have no direct equivalent. |
| `--default-backend-service` | `--default-backend-service` | Use `namespace/servicename`. The service is validated at startup; without it N42 Gateway serves its built-in 404 page. Global `default-backend-redirect` and `default-backend-redirect-code` can redirect unmatched requests instead. |
| `--default-ssl-certificate` | `--default-ssl-certificate` | Use `namespace/secretname`; N42 Gateway uses a self-signed certificate if the secret is missing. |
| `--publish-service`, `--publish-status-address` | `--publish-service`, `--publish-address`, `--update-status` | Configure these so Ingress status addresses point at the N42 Gateway load balancer instead of node IPs; check the Helm `controller.publishService.enabled` value. N42 Gateway validates the publish Service at startup. |
| `--tcp-services-configmap` | `--tcp-services-configmap` or `tcp-service-port` annotations | The ConfigMap flag is supported but deprecated in N42 Gateway; prefer the configuration key for new resources. N42 Gateway's ConfigMap value grammar is different (additional proxy-protocol, TLS, check and CA fields), so rewrite and test entries. |
| `--udp-services-configmap` | Not supported | HAProxy cannot route UDP. |
| `--enable-ssl-passthrough` | `ssl-passthrough: "true"` on the Ingress/host | N42 Gateway enables passthrough per host instead of with a global flag. |
| `--annotations-prefix` | `--annotations-prefix` | Default list is `n42-gateway.github.io,haproxy-ingress.github.io,ingress.kubernetes.io`; `nginx.ingress.kubernetes.io` is not included. |
| `proxy-body-size` | `proxy-body-size` | Can be set as a ConfigMap default or per Ingress path. N42 Gateway defaults to unlimited; ingress-nginx defaults to `1m`. |
| `proxy-connect-timeout`, `proxy-read-timeout`, `proxy-send-timeout` | `timeout-connect`, `timeout-server` | Include explicit time suffixes; see the timeout mapping above. |
| `load-balance` | `balance-algorithm` | Backend scoped. N42 Gateway accepts HAProxy algorithm names and defaults to `random(2)`; ingress-nginx defaults to round-robin (`round_robin` in ingress-nginx, `roundrobin` in N42 Gateway). See the annotation mapping above for unsupported algorithms. |
| `worker-processes`, `max-worker-connections` | `nbthread`, `max-connections` | HAProxy uses a multi-threaded process model; do not copy nginx worker counts blindly. N42 Gateway's default `max-connections` is `2000` globally, while ingress-nginx defaults to `16384` per worker, so capacity must be reviewed and load-tested. |
| `use-proxy-protocol` | `use-proxy-protocol` | Frontend scoped. Set it in the global ConfigMap; per-Ingress frontend keys require a custom `http-frontend`. Outbound proxy protocol uses `proxy-protocol`; TCP and stats have separate keys. |
| `use-forwarded-headers`, `compute-full-forwarded-for` | `forwardfor` (`add`, `update`, `ignore`, `ifmissing`) | Global scoped. N42 Gateway defaults to `add` (replaces XFF and preserves original in `X-Original-Forwarded-For`); `update` preserves and appends. Set `use-forwarded-proto` (Frontend, default `true`) and `real-ip-hdr`/`original-forwarded-for-hdr` as needed and audit spoofing behavior. |
| `enable-real-ip`, `proxy-real-ip-cidr` | `forwardfor`, `real-ip-hdr`, `allowlist-source-header`, or `use-proxy-protocol` | There is no direct trusted-CIDR key. Prefer PROXY protocol from a trusted L4 load balancer; `forwardfor` only controls headers emitted, not which incoming headers are trusted. |
| `ssl-protocols`, `ssl-ciphers` | `ssl-options`, `ssl-ciphers`, `ssl-cipher-suites` | Review the N42 Gateway defaults; TLS 1.0/1.1 and SSLv3 are disabled by default. |
| `hsts`, `hsts-max-age`, `hsts-include-subdomains`, `hsts-preload` | Same key names in the ConfigMap or annotations | N42 Gateway defaults are `hsts: true`, `hsts-max-age: 15768000`, `hsts-include-subdomains: false`, `hsts-preload: false` and the header is sent only on HTTPS responses. ingress-nginx defaults include subdomains and a one-year max-age; set these explicitly to preserve browser policy. |
| `use-http2` | `tls-alpn` | N42 Gateway advertises `h2,http/1.1` by default; set `tls-alpn: http/1.1` to disable HTTP/2. Backend HTTP/2 is controlled by `backend-protocol`. |
| `keep-alive` | `timeout-keep-alive`, `timeout-client` | ingress-nginx `keep-alive` is unitless seconds (default 75); N42 Gateway timeout values require a suffix and default to `timeout-keep-alive: 1m` and `timeout-client: 50s`. Test long-lived connections, websockets and long polling. |
| `custom-http-errors` | `http-response-<code>` keys and `--default-backend-service` | `http-response-<code>` overwrites responses generated by HAProxy/N42 Gateway, not responses generated by the backend. Scopes vary: `404` is Global (set in the global ConfigMap, not an Ingress annotation), `421`/`495`/`496` are Host scoped, and most other codes are Backend scoped. It cannot replicate nginx `error_page` interception to a custom Service. |
| `proxy-set-headers` | `headers`, `request-set-headers`, `response-set-headers` | Header mappings are N42 Gateway configuration keys, not an nginx-style ConfigMap reference; convert the referenced header ConfigMap into multiline `Header: value` values. |
| `enable-modsecurity`, `enable-owasp-modsecurity-crs`, `modsecurity-snippet` | `waf: modsecurity` and `modsecurity-endpoints` | Requires deploying and configuring an external ModSecurity/Coraza SPOA agent; ModSecurity/CRS rules are configured on that agent, not in the Ingress ConfigMap. `waf-mode` defaults to `deny` when `waf` is set; use `detect` for monitoring. |
| `log-format-upstream`, `access-log-path` | `http-log-format`, `syslog-endpoint`, `syslog-format` | HAProxy log format and syslog collection differ from nginx log formats; N42 Gateway does not create an nginx-style access-log file, so configure `syslog-endpoint` (UDP `IP:port`) to ship access logs. `disable-access-log` and the `enable-access-log` annotation have no direct keys; rewrite parsers and dashboards. |
| nginx controller metrics | N42 Gateway controller metrics and HAProxy metrics | Controller metrics use the `n42gateway_` prefix by default (change with `--metrics-namespace`) and are exposed on `:10254/metrics`; HAProxy metrics use `prometheus-port`. Update Prometheus scrape targets, rules, dashboards and alerts. |

For frontend-scoped keys such as `use-proxy-protocol`, `use-forwarded-proto` and `redirect-to-code`, note the N42 Gateway scope rule: setting them in the global or IngressClass ConfigMap configures the defaults, while setting them as an Ingress annotation requires a custom `http-frontend` for that Ingress. See [HTTP Frontends]({{% relref "/docs/configuration/keys#http-frontends" %}}) and the [Scope]({{% relref "/docs/configuration/keys#scope" %}}) documentation.

## Migrating TLS and certificates

1. Keep `spec.tls` entries unchanged when moving an Ingress to N42 Gateway. A TLS secret must contain `tls.crt` and `tls.key`.
2. Validate that certificates match every Ingress hostname using SANs (CN-only certificate matching is not supported by current releases). N42 Gateway's docs expose `--verify-hostname` (default `true`), but do not rely on it as the only check; validate SANs explicitly and test your target release's certificate handling in staging.
3. Translate `--default-ssl-certificate=namespace/secret` to the same N42 Gateway option. If neither the secret nor `spec.tls.secretName` is present, N42 Gateway serves a self-signed certificate.
4. If an ingress-nginx host relied on HTTPS redirection without declaring `spec.tls`, distinguish where TLS terminates. If N42 Gateway terminates TLS, add `spec.tls` or set `ssl-always-add-https: "true"` and `ssl-redirect: "true"` for that host (or as a ConfigMap default). If TLS is offloaded externally and the load balancer forwards HTTP, using `ssl-always-add-https` can cause redirect loops or certificate errors behind the load balancer; review `http-passthrough` and `use-forwarded-proto` instead. Without either, N42 Gateway only adds the host to the HTTP frontend and ignores `ssl-redirect`.
5. N42 Gateway's default redirect status code is `302` (`ssl-redirect-code` in the global ConfigMap) whereas ingress-nginx defaults to `308`; set `ssl-redirect-code: "308"` to keep the old redirect code.
6. Cross-namespace Secret access is denied by default. If an Ingress references a certificate or CA in another namespace, enable it explicitly with `--allow-cross-namespace` or the `cross-namespace-secrets-*` configuration keys after reviewing the security impact.
7. TLS versions and ciphers are configured with `ssl-options`, `ssl-ciphers` and `ssl-cipher-suites`. N42 Gateway's defaults disable SSLv3/TLS 1.0/TLS 1.1; test legacy clients before copying old nginx cipher strings.

## Cutting over and validating

1. **Install N42 Gateway side by side** using the [Getting Started guide]({{% relref "/docs/getting-started" %}}), with its own IngressClass and Service/LoadBalancer. Confirm the controller pods are healthy and that `/metrics` reports a successful last update (`n42gateway_update_success`).
2. **Apply the global ConfigMap** with translated settings. Check the N42 Gateway logs for ignored keys, invalid values or certificate warnings.
3. **Prepare migrated Ingress manifests** with the N42 Gateway class and translated annotations. For zero-downtime cutover, create parallel Ingress resources and leave the ingress-nginx originals serving until DNS/LoadBalancer traffic has moved.
4. **Test against the N42 Gateway data plane**, not just the Ingress status. Point a test hostname at the N42 Gateway Service or nodes using DNS or `/etc/hosts`, then test HTTPS, HTTP redirects, HSTS, path rewrites, large request bodies, timeouts, authentication, CORS, allowlists, websockets/gRPC and the default backend.
5. **Move production traffic in batches.** Update DNS records or load balancer backends from ingress-nginx to N42 Gateway per hostname or batch, and allow for DNS TTL. Only change the class of an existing single Ingress after its traffic is on N42 Gateway, or during the maintenance window; otherwise ingress-nginx stops configuring it before N42 Gateway receives traffic.
6. **Remove old resources after validation.** Once a host or batch is stable, delete the parallel ingress-nginx Ingress copy or restore a class change if you edited in place.
7. **Verify status and observability.** Confirm Ingress status addresses show the N42 Gateway load balancer, and update Prometheus scrape targets, dashboards and alerts for the new metric names.

Useful checks during validation:

```bash
kubectl get ingress -A
kubectl -n n42-gateway-system get pods
kubectl -n n42-gateway-system logs -l app.kubernetes.io/name=n42-gateway --tail=100
curl -vk https://app.example.com/healthz
curl -sS -o /dev/null -w '%{http_code}\n' http://app.example.com/
curl -sS -I https://app.example.com/ | grep -iE 'strict-transport-security|server|location'
```

## Decommissioning ingress-nginx

After all traffic has been served by N42 Gateway long enough to cover the rollback window:

* Confirm ingress-nginx metrics and access logs show no remaining production traffic.
* Remove DNS records and load balancer backends pointing to ingress-nginx.
* Uninstall the ingress-nginx Helm release or delete its Deployment, Service, ConfigMap, RBAC and namespace.
* Delete any leftover ingress-nginx `ValidatingWebhookConfiguration` or admission resources if they were not removed with the release. A stale webhook with `failurePolicy: Fail` can block future Ingress updates.
* Remove old `nginx.ingress.kubernetes.io/*` annotations in a follow-up cleanup commit, and remove the `nginx` IngressClass once no Ingress resources reference it.

## Rollback

Keep the ingress-nginx namespace, Helm values, ConfigMap and original Ingress manifests until rollback is no longer needed.

* If the original ingress-nginx Ingress resources are still present (parallel copies) and ingress-nginx is still running, point DNS/LoadBalancer traffic back to the ingress-nginx Service and confirm traffic returns; no Ingress manifests need to change.
* If you edited a single Ingress resource in place, restore its original annotations/class from `ingress-backup.yaml`, ensure ingress-nginx is serving it, and point DNS/LoadBalancer traffic back.
* If ingress-nginx was uninstalled, reinstall it with the backed-up Helm values and ConfigMap, reapply the original Ingress and IngressClass resources, and only then point DNS/LoadBalancer traffic back to it. Remove any temporary N42 Gateway-only resources once rollback is complete.

## Common gotchas

* **Changing only the annotation prefix is not enough.** Several ingress-nginx keys have different names, scopes or value syntax; many nginx features have no N42 Gateway equivalent.
* **`rewrite-target` captures use `\1`/`\2` in HAProxy syntax**, not nginx `$1`/`$2`. N42 Gateway regex is case-sensitive POSIX ERE and per path, while ingress-nginx regex is PCRE and can affect all paths for a host. Set `pathType: ImplementationSpecific` plus `path-type: regex`, add `$` for exact matches, and test every path.
* **`pathType: ImplementationSpecific` defaults to `begin`** in N42 Gateway, a case-insensitive prefix match, unless the `path-type` annotation selects another mode (`exact`, `prefix`, `begin`, `regex`). Kubernetes `Exact`/`Prefix` specs override `path-type`; set the field explicitly if ingress-nginx used a different matching mode.
* **Default N42 Gateway class is `n42`**, not `nginx`. Unclassified Ingress resources are ignored unless `--watch-ingress-without-class` is enabled. Do not create two default IngressClasses.
* **Defaults differ from ingress-nginx.** N42 Gateway defaults include HSTS with `hsts-include-subdomains: false` and max-age `15768000` (ingress-nginx defaults include subdomains and `31536000`), unlimited request body size (vs `1m`), `random(2)` load balancing (vs round-robin), a `50s` backend inactivity timeout, `max-connections: 2000` globally, active TCP health checks every `2s`, and TLS 1.0/1.1 disabled. Compare these with your ingress-nginx ConfigMap rather than assuming parity.
* **`ssl-redirect` depends on TLS configuration.** Add `spec.tls` or `ssl-always-add-https` for hosts where N42 Gateway terminates TLS and must redirect to HTTPS; avoid `ssl-always-add-https` behind external TLS offload (review `http-passthrough` and `use-forwarded-proto` instead). N42 Gateway's default redirect code is `302`; ingress-nginx's is `308`.
* **Default HTTP/HTTPS frontends are created on demand in v0.17.** If no migrated Ingress declares `spec.tls` and no Gateway listener uses 443, the HTTPS listener may not be created; set global `create-default-frontends: "true"` if 80/443 must always be bound.
* **Frontend-scoped keys on Ingress resources need a custom `http-frontend`.** Use the global ConfigMap for cluster-wide defaults.
* **Client IP, rate limits and forwarded headers differ.** N42 Gateway's allowlists and rate limits use HAProxy's source address; behind an L4/L7 load balancer this can be the load balancer IP even if X-Forwarded-For is present. Use `use-proxy-protocol` when the load balancer supports it, and audit `forwardfor` behavior. There is no `real_ip` trusted-CIDR key. Also, `limit-rps` tracks connection rate rather than HTTP request rate; use a `config-backend-early` snippet with `http_req_rate` if you need true request-rate limiting.
* **mTLS header contract changes.** N42 Gateway sends `X-SSL-Client-DN`, `X-SSL-Client-CN` and `X-SSL-Client-SHA1`, plus base64 DER `X-SSL-Client-Cert` when `auth-tls-cert-header: "true"`, instead of ingress-nginx's `ssl-client-*` headers and URL-encoded PEM. `optional_no_ca` bypasses validation, and errors return 495/496. Update apps and test failure paths.
* **There is no admission webhook.** Invalid or unknown annotations are accepted by the Kubernetes API server and ignored or logged by the controller. Validate manifests in CI, monitor controller logs and `n42gateway_update_success`, and remove ingress-nginx's webhook when decommissioning it.
* **Active health checks are on by default.** N42 Gateway health-checks backends every `2s` with TCP checks by default; set `health-check-uri` for HTTP checks or `health-check-interval: "0"` to disable them.
* **UDP is not supported.** Move UDP services to a different solution before decommissioning ingress-nginx.
* **nginx snippets do not run.** `configuration-snippet`, `server-snippet` and `http-snippet` must be replaced by N42 Gateway keys or rewritten as HAProxy configuration with a different scope and syntax. Restrict annotation snippets with `--disable-config-keywords` if needed.
* **Metrics and log formats change.** Update Prometheus rules, dashboards and log parsing for `n42gateway_*` metrics and HAProxy access logs.

## Need help?

If an annotation or behavior has no obvious mapping, check [Configuration keys]({{% relref "/docs/configuration/keys" %}}), [Command-line options]({{% relref "/docs/configuration/command-line" %}}), [Gateway API]({{% relref "/docs/configuration/gateway-api" %}}) and the [FAQ]({{% relref "/docs/faq" %}}). If you find a missing migration pattern, open a GitHub issue or discuss it in the community channels linked from the [README](https://github.com/n42-gateway/n42-gateway#readme).
