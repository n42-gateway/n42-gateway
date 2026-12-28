# CHANGELOG v0.17 branch

* [Major improvements](#major-improvements)
* [Upgrade notes - read before upgrade from v0.16!](#upgrade-notes)
* [Contributors](#contributors)
* [v0.17.1](#v0171)
  * [Reference](#reference-r1)
  * [Release notes](#release-notes-r1)
  * [Fixes and Improvements](#fixes-and-improvements-r1)
* [v0.17.0](#v0170)
  * [Reference](#reference-r0)
  * [Release notes](#release-notes-r0)
  * [Fixes and Improvements](#fixes-and-improvements-r0)
* [v0.17.0-beta.3](#v0170-beta3)
  * [Reference](#reference-b3)
  * [Release notes](#release-notes-b3)
  * [Fixes and Improvements](#fixes-and-improvements-b3)
* [v0.17.0-beta.2](#v0170-beta2)
  * [Reference](#reference-b2)
  * [Release notes](#release-notes-b2)
  * [Improvements](#improvements-b2)
  * [Fixes](#fixes-b2)
* [v0.17.0-beta.1](#v0170-beta1)
  * [Reference](#reference-b1)
  * [Release notes](#release-notes-b1)
  * [Improvements](#improvements-b1)
  * [Fixes](#fixes-b1)
* [v0.17.0-alpha.3](#v0170-alpha3)
  * [Reference](#reference-a3)
  * [Release notes](#release-notes-a3)
  * [Improvements](#improvements-a3)
  * [Fixes](#fixes-a3)
* [v0.17.0-alpha.2](#v0170-alpha2)
  * [Reference](#reference-a2)
  * [Release notes](#release-notes-a2)
  * [Improvements](#improvements-a2)
  * [Fixes](#fixes-a2)
* [v0.17.0-alpha.1](#v0170-alpha1)
  * [Reference](#reference-a1)
  * [Release notes](#release-notes-a1)
  * [Improvements](#improvements-a1)
  * [Fixes](#fixes-a1)

## Major improvements

Highlights of this version:

* Branding changed from HAProxy Ingress to N42 Gateway 
* Embedded HAProxy version update from 2.8 to 3.0.
* Gateway API compliant implementation. Support of HTTPRoute, TLSRoute and TCPRoute APIs, although the last one does not have compliance tests yet.
* Support of multiple HTTP(S) frontends on distinct TCP port number.
* Use of `add server` and `del server` API calls during scale-out and scale-in operations.

## Upgrade notes

Breaking backward compatibility from v0.16:

* The branding update need a special attention when upgrading to `v0.17.0-alpha.3` and newer, see the [migration guide](https://n42-gateway.github.io/v0.17/docs/migration-guide/).
* HAProxy versions older than 2.6 are no longer supported in the External HAProxy deployment.
* Gateway API updated from v1.0 to v1.6, which drops support to Gateway and HTTPRoute v1alpha2.
* The default HTTP and HTTPS frontends are created only if an Ingress or Gateway API resource references it. The old behavior of always having HTTP(S) binding their TCP ports can be achieved using [`create-default-frontends`](https://haproxy-ingress.github.io/v0.17/docs/configuration/keys/#bind-port) configuration key.
* All the CORS response headers are removed if Origin request header is missing or not authorized. This improves compliance and simplifies the configuration.
* Plain HTTP Passthrough, formerly known as Fronting Proxy, was redesigned for the multiple HTTP(S) frontends support, and its configuration was simplified. Give it a special attention during tests and check the new documentation: [HTTP Passthrough](https://haproxy-ingress.github.io/v0.17/docs/configuration/keys/#http-passthrough).

A refactor was made on internal HAProxy model to support multiple HTTP(S) frontends, this is the biggest refactor since the v0.8 one in the converter code. Although there are no known backward compatibility changes beyond the ones already reported, it is suggested to thoroughly observe v0.17 on test and staging environments before migrate to production. Do not hesitate to file an issue if you find a misbehavior.

## Contributors

* Alexander Stephan ([alexanderstephan](https://github.com/alexanderstephan))
* Andrej Baran ([andrejbaran](https://github.com/andrejbaran))
* Andrew Melo ([PerilousApricot](https://github.com/PerilousApricot))
* Arthur Le Roux ([arthlr](https://github.com/arthlr))
* asHasnain ([asHasnain](https://github.com/asHasnain))
* Ask Bjørn Hansen ([abh](https://github.com/abh))
* Bagas Purwa S ([bapung](https://github.com/bapung))
* Christian Menges ([Garfield96](https://github.com/Garfield96))
* CodeOpsAI ([CodeOpsAI](https://github.com/CodeOpsAI))
* Fabrice Clementz ([fabriceclementz](https://github.com/fabriceclementz))
* hayden ([onelapahead](https://github.com/onelapahead))
* Haydn Evans ([haydn-j-evans](https://github.com/haydn-j-evans))
* Ian Roberts ([ianroberts](https://github.com/ianroberts))
* Joao Morais ([jcmoraisjr](https://github.com/jcmoraisjr))
* Josh Soref ([jsoref](https://github.com/jsoref))
* Lola Delannoy ([spnngl](https://github.com/spnngl))
* Marek Słabicki ([thaniri](https://github.com/thaniri))
* Mia Mouret ([mia-mouret](https://github.com/mia-mouret))
* Nadia Santalla ([nadiamoe](https://github.com/nadiamoe))
* Pedro Gonçalves ([PerGon](https://github.com/PerGon))
* Pranay Mishra ([pranaybm](https://github.com/pranaybm))
* Silvio Knizek ([killermoehre](https://github.com/killermoehre))
* Vladimir Kozhukalov ([kozhukalov](https://github.com/kozhukalov))
* wzhiana ([wzhiana](https://github.com/wzhiana))

# v0.17.1

## Reference (r1)

* Changelog and release notes: [v0.17.1](https://github.com/n42-gateway/n42-gateway/blob/master/CHANGELOG/CHANGELOG-v0.17.md#v0171)
* Release date: `2026-12-27`
* Helm chart: `--version 0.17.1`
* Image (GHCR): `ghcr.io/n42-gateway/n42-gateway:v0.17.1`
* Image (Quay): `quay.io/n42-gateway/n42-gateway:v0.17.1`
* Embedded HAProxy version: `3.0.33`
* GitHub release: `https://github.com/n42-gateway/n42-gateway/releases/tag/v0.17.1`

## Release notes (r1)

This release fixes known vulnerabilities found on v0.17 branch:

- EZO Labs Security ([@superbot-helper](https://github.com/superbot-helper)) and Özgün Kültekin ([@oz9un](https://github.com/oz9un)) reported the ability of an authenticated user with Ingress write permission on any namespace to redirect any request to an arbitrary backend server. This is a critical vulnerability, roughly CVSS 9. A CVE will be issued shortly through GitHub Security Advisory.
- Update base image and Go, which fixes a number of reported CVEs on OS libraries, Go's stdlib and dependencies.

Other updates:

- Update embedded HAProxy from 3.0.31 to 3.0.33 - we missed 3.0.35, already released, due to the missing of a pre-built image when this release was being prepared.
- Fix hosts randomly answering 404 when `strict-host` is enabled and the host declares a `/` path with begin match (`pathType: ImplementationSpecific`). [#1610](https://github.com/n42-gateway/n42-gateway/pull/1610) ([@spnngl](https://github.com/spnngl))
- Fix repeated HAProxy reloads when multiple TLS hosts are routed to the same Service. [#1611](https://github.com/n42-gateway/n42-gateway/pull/1611) ([@jseiden12](https://github.com/jseiden12))
- `--reload-on-configmap-change` accepts the directory where the ConfigMap is mounted in the controller container, in the `namespace/name=/mount/dir` format. If declared, HAProxy is reloaded only after Kubernetes updates the mounted files. Without it HAProxy is still reloaded as soon as the ConfigMap changes, which usually happens before the files are updated. [#1614](https://github.com/n42-gateway/n42-gateway/pull/1614) ([@alilxxey](https://github.com/alilxxey))
- Fix the address status of an Ingress that moved to another controller's class: the controller that lost it no longer overwrites the new controller's address. [#1620](https://github.com/n42-gateway/n42-gateway/pull/1620) ([@dirtyvanity](https://github.com/dirtyvanity))
- Gateway API `RequestRedirect` filters now keep the request's query string in the `Location` header. [#1648](https://github.com/n42-gateway/n42-gateway/pull/1648) ([@imeerkhurram](https://github.com/imeerkhurram))
- Gateway API: Service annotations, for example `config-backend` and `allowlist-source-range`, now apply to the backend of an HTTPRoute, TCPRoute or TLSRoute that attaches to more than 1 listener. Before, the converter reset these keys to their default values. [#1655](https://github.com/n42-gateway/n42-gateway/pull/1655) ([@thaniri](https://github.com/thaniri))
- `cors-max-age` now rejects negative values and values that are too large. For these values, the controller logs a warning and uses the default value. Values such as `+5` and `007` are normalized to `5` and `7`. [#1662](https://github.com/n42-gateway/n42-gateway/pull/1662) ([@thaniri](https://github.com/thaniri))
- Backend and Path scoped keys on the Service behind a passthrough TLSRoute are now applied. Services that already carry such keys, for example an allow list, will start to have them enforced. [#1664](https://github.com/n42-gateway/n42-gateway/pull/1664) ([@Adham-Kiwan](https://github.com/Adham-Kiwan))
- `cors-allow-methods` now accepts `*`. The response then copies the method from the `Access-Control-Request-Method` request header. [#1663](https://github.com/n42-gateway/n42-gateway/pull/1663) ([@thaniri](https://github.com/thaniri))
- Frontend scoped keys, like `use-proxy-protocol`, is applied on HTTPS frontends created via `ssl-always-add-https` and none of the ingress resources have TLS configured. Before this update, at least one of the ingress resources should have TLS configured in order to have frontend scoped keys applied, like `use-proxy-protocol`. [#1668](https://github.com/n42-gateway/n42-gateway/pull/1668) ([@jcmoraisjr](https://github.com/jcmoraisjr))

Dependencies:

- embedded haproxy from 3.0.31 to 3.0.33
- go from 1.27.4 to 1.27.5
- client-go from v0.37.2 to v0.37.4

## Fixes and improvements (r1)

New fixes and improvements since `v0.17.0`:

* doc: fix description of response-del-headers and response-set-headers [#1577](https://github.com/n42-gateway/n42-gateway/pull/1577) (chitoku-k)
* fix: don't override root path with strict-host default backend [#1610](https://github.com/n42-gateway/n42-gateway/pull/1610) (jcmoraisjr)
* fix: stable path order of hosts sharing a backend [#1611](https://github.com/n42-gateway/n42-gateway/pull/1611) (jcmoraisjr)
* fix: wait for mounted files on --reload-on-configmap-change [#1614](https://github.com/n42-gateway/n42-gateway/pull/1614) (jcmoraisjr)
* fix: leave ingress status alone after its class moves to another controller [#1620](https://github.com/n42-gateway/n42-gateway/pull/1620) (jcmoraisjr)
* test: improve rewrite-url tests [#1624](https://github.com/n42-gateway/n42-gateway/pull/1624) (jcmoraisjr)
* fix: keep query string on gateway api redirects [#1648](https://github.com/n42-gateway/n42-gateway/pull/1648) (jcmoraisjr)
* fix: Fix service annotations lost on Gateway Kinds when more than one listener is used [#1655](https://github.com/n42-gateway/n42-gateway/pull/1655) (jcmoraisjr)
* docs: fix class names and default values that differ from the code [#1656](https://github.com/n42-gateway/n42-gateway/pull/1656) (jcmoraisjr)
* fix: reject negative and out-of-range cors-max-age values [#1662](https://github.com/n42-gateway/n42-gateway/pull/1662) (jcmoraisjr)
* fix(gateway): apply Service annotations to TLSRoute passthrough backends [#1664](https://github.com/n42-gateway/n42-gateway/pull/1664) (jcmoraisjr)
* fix: accept the wildcard in cors-allow-methods [#1663](https://github.com/n42-gateway/n42-gateway/pull/1663) (jcmoraisjr)
* fix: process frontend scoped keys on deferred frontend creation [#1668](https://github.com/n42-gateway/n42-gateway/pull/1668) (jcmoraisjr)
* bump embedded haproxy from 3.0.31 to 3.0.35 [da50171](https://github.com/n42-gateway/n42-gateway/commit/da50171790876bcb0a27d433186dcd0089ab7fbd) (Joao Morais)
* bump go from 1.27.4 to 1.27.5 [f43c573](https://github.com/n42-gateway/n42-gateway/commit/f43c573829b126d5e59ffa5330bb7ebeb50bbd35) (Joao Morais)
* bump client-go from v0.37.2 to v0.37.4 [0d97b70](https://github.com/n42-gateway/n42-gateway/commit/0d97b701b6ade9398dc11b68fb63a4a7ca726edf) (Joao Morais)
* bump dependencies [69bb1e5](https://github.com/n42-gateway/n42-gateway/commit/69bb1e5ff85eafc73f48cd28a51d6324e21029e6) (Joao Morais)
* revert embedded haproxy version from 3.0.35 to 3.0.33 [2ba9f3c](https://github.com/n42-gateway/n42-gateway/commit/2ba9f3ca662e3717c115b57313d9adb8d8dd4c2c) (Joao Morais)
* fix: filter host and path using control bytes [#1670](https://github.com/n42-gateway/n42-gateway/pull/1670) (jcmoraisjr)

# v0.17.0

## Reference (r0)

* Changelog and release notes: [v0.17.0](https://github.com/n42-gateway/n42-gateway/blob/master/CHANGELOG/CHANGELOG-v0.17.md#v0170)
* Release date: `2026-11-30`
* Helm chart: `--version 0.17.0`
* Image (GHCR): `ghcr.io/n42-gateway/n42-gateway:v0.17.0`
* Image (Quay): `quay.io/n42-gateway/n42-gateway:v0.17.0`
* Embedded HAProxy version: `3.0.31`
* GitHub release: `https://github.com/n42-gateway/n42-gateway/releases/tag/v0.17.0`

## Release notes (r0)

This is the first General Availability version of N42 Gateway. It is binary equivalent to `v0.17.0-beta.3`, changing only the new page for the [Release Schedule](https://n42-gateway.github.io/v0.17/docs/release-schedule/).

v0.17 highlights include:

* Branding change: now HAProxy Ingress is N42 Gateway, the rename is intended to reduce confusion between projects and commercial products from HAProxy Technologies. More about the rename in this [blog post](https://joaomora.is/articles/2026/introducing-n42-gateway/).
* HAProxy update: as always happens on minor versions, the embedded HAProxy version is being updated - v0.17 uses HAProxy 3.0. A newer HAProxy version can always be configured via the External HAProxy configuration, more about it in the [External HAProxy documentation page](https://n42-gateway.github.io/examples/external-haproxy/).
* Gateway API: v0.17 is the first HAProxy Ingress / N42 Gateway compliant with Gateway API - it passes the HTTP and TLS conformance tests.
* Multiple HTTP(S) frontends: now the controller has the ability to configure more listening HTTP and HTTPS ports on a single configuration. This is a pre-requisite for Gateway API conformance, also implemented for the Ingress API. More about multi HTTP and HTTPs frontends in the [HTTP Frontends documentation](https://n42-gateway.github.io/v0.17/docs/configuration/keys/#http-frontends).
* `add server` and `del server` runtime API: Backend servers can be dynamically added and removed, avoiding the need of pre-configured backend server slots. More about the new runtime API call support in the [Dynamic Scaling documentation](https://n42-gateway.github.io/v0.17/docs/configuration/keys/#dynamic-scaling).

## Fixes and improvements (r0)

New fixes and improvements since `v0.17.0-beta.3`:

* docs: release schedule [3c8a31e](https://github.com/n42-gateway/n42-gateway/commit/3c8a31efff1ece6aea54d566bc4520c3045fdfe8) (Joao Morais)

# v0.17.0-beta.3

## Reference (b3)

* Changelog and release notes: [v0.17.0-beta.3](https://github.com/n42-gateway/n42-gateway/blob/master/CHANGELOG/CHANGELOG-v0.17.md#v0170-beta3)
* Release date: `2026-11-25`
* Helm chart: `--version 0.17.0-beta.3 --devel`
* Image (GHCR): `ghcr.io/n42-gateway/n42-gateway:v0.17.0-beta.3`
* Image (Quay): `quay.io/n42-gateway/n42-gateway:v0.17.0-beta.3`
* Embedded HAProxy version: `3.0.31`
* GitHub release: `https://github.com/n42-gateway/n42-gateway/releases/tag/v0.17.0-beta.3`

## Release notes (b3)

This is the third and last beta version of the v0.17 branch, which fixes known vulnerabilities:

- Hadi Assalem reported the ability of an authenticated user with Ingress write permission on any namespace to execute arbitrary code in the HAProxy container. This is a critical vulnerability, roughly CVSS 9. A CVE will be issued shortly through GitHub Security Advisory.
- Update embedded HAProxy, this fixes known vulnerabilities including DDoS from an unauthenticated user on h2 connections.
- Update base image and Go, which fixes a number of reported CVEs on OS libraries, Go's stdlib and dependencies.

Other improvements:

- Fix the missing of a reload in case a non dynamic cookie value changes. This should lead to unexpected reloads when dynamic update is enabled. Revise the cookie settings if this happens, like enabling `session-cookie-dynamic` or using `session-cookie-value-strategy` as the server name.
- Ensures that a hostname matching a wildcard certificate responds on HTTPS requests. This impacts hostnames matching wildcard certificates but responding HTTP only; after the update, requests to these hostnames might respond with a redirect depending on the ssl-redirect configuration.

Last but not least: the HAProxy container does not mount the controller's service account when External HAProxy is used. Prefer to configure HAProxy as a sidecar container for security reasons. See [External HAProxy documentation](https://n42-gateway.github.io/examples/external-haproxy/).

Dependencies:

- embedded haproxy from 3.0.30 to 3.0.31
- go from 1.27.3 to 1.27.4

## Fixes and improvements (b3)

New fixes and improvements since `v0.17.0-beta.2`:

* fix(security): bump embedded haproxy from 3.0.30 to 3.0.31 [#1584](https://github.com/n42-gateway/n42-gateway/pull/1584) (fabriceclementz)
* bump dependencies [13f7512](https://github.com/n42-gateway/n42-gateway/commit/13f7512f4dc4ce22aa4320bdd308921fad0c72ee) (Joao Morais)
* bump go from 1.27.3 to 1.27.4 [36abdc7](https://github.com/n42-gateway/n42-gateway/commit/36abdc7f831b2ff2d775a2c886f6446fb2f0e05f) (Joao Morais)
* fix: trim trailing lines from single line configs [#1590](https://github.com/n42-gateway/n42-gateway/pull/1590) (jcmoraisjr)
* fix: reload if need to preserve cookie value [#1595](https://github.com/n42-gateway/n42-gateway/pull/1595) (jcmoraisjr)
* fix: configure https on hosts matching wildcard [#1596](https://github.com/n42-gateway/n42-gateway/pull/1596) (jcmoraisjr)

# v0.17.0-beta.2

## Reference (b2)

* Release date: `2026-11-04`
* Helm chart: `--version 0.17.0-beta.2 --devel`
* Image (GHCR): `ghcr.io/n42-gateway/n42-gateway:v0.17.0-beta.2`
* Image (Quay): `quay.io/n42-gateway/n42-gateway:v0.17.0-beta.2`
* Embedded HAProxy version: `3.0.30`
* GitHub release: `https://github.com/n42-gateway/n42-gateway/releases/tag/v0.17.0-beta.2`

## Release notes (b2)

This is the second beta version of the v0.17 branch, which brings the following improvements:

- Add `--reload-on-configmap-change` flag: accepts a comma-separated list of ConfigMaps in `namespace/name` format. When any listed ConfigMap changes, a full HAProxy reload is triggered. Useful when auxiliary configuration is delivered via mounted ConfigMap volumes.
- New attributes to the Helm Chart: runtimeClassName, autoscaling.behavior, logs.lifecycle.

This release also fixes the following issues:

- Updated Go and N42 Gateway dependencies, which fixes known vulnerabilities including CVE-2026-111943 so that eMudhra signed certificates are no longer trusted.
- Fixed an issue where globally configuring `var-namespace: "true"` would cause nil pointer panics when Ingresses using `haproxy-ingress.github.io/redirect-to` were introduced.
- Failed HAProxy reloads are now retried after `--reload-retry` when `--reload-interval` is `0` (the default). Before, the retry ran but skipped the reload because the controller treated the failed configuration as already applied.
- Fixed an issue where an Ingress without a hostname using `haproxy-ingress.github.io/redirect-to` would cause nil pointer panics.
- Fixed the controller address in the status of Gateway and Ingress resources when the address is calculated from the controller pods. The address was being fully removed when a new pod is still pending (e.g. rolling updates) or its node was deleted and the pod wasn't removed yet. Also, a terminating pod was maintained in the address status, now it is removed just after its status reach terminating.
- Fixes the HAProxy reload on external HAProxy mode. Before this update, the controller should stuck reloading HAProxy if the sidecar crashed or was restarted due to liveness failure. Now the controller skips the wait altogether on HAProxy 2.7 and newer, and fixes the reload count check on older versions.
- Fixed missing address status on Ingress and Gateway resources changed during a failed reconciliation.
- Helm Chart: fixed quote of the global ConfigMap data

Dependencies:

- embedded haproxy from 3.0.29 to 3.0.30
- client-go from v0.37.1 to v0.37.2
- go from 1.27.2 to 1.27.3

## Improvements (b2)

New features and improvements since `v0.17.0-beta.1`:

* feat: add --reload-on-configmap-change flag to trigger HAProxy reload… [#1564](https://github.com/n42-gateway/n42-gateway/pull/1564) (asHasnain)
  * Command-line options:
    * [`--reload-on-configmap-change`](https://n42-gateway.github.io/v0.17/docs/configuration/command-line/#reload-on-configmap-change)
* bump embedded haproxy from 3.0.29 to 3.0.30 [0bf6409](https://github.com/n42-gateway/n42-gateway/commit/0bf6409738dfa2484c0945c5efa1db4367e5328c) (Joao Morais)
* bump client-go from v0.37.1 to v0.37.2 [c32c3f5](https://github.com/n42-gateway/n42-gateway/commit/c32c3f501443211baffd42ed1af6c35819b82bb0) (Joao Morais)
* bump dependencies [1a35197](https://github.com/n42-gateway/n42-gateway/commit/1a351978182cf17acf1842c51b6b7d521cf8a320) (Joao Morais)

Chart improvements since `v0.17.0-beta.1`:

* Access logs lifecycle [#110](https://github.com/n42-gateway/charts/pull/110) (PerGon)
* feat: add HPA behavior configuration support [#111](https://github.com/n42-gateway/charts/pull/111) (PerGon)
* Add runtimeClassName [#113](https://github.com/n42-gateway/charts/pull/113) (jsoref)
* Fix spelling [#114](https://github.com/n42-gateway/charts/pull/114) (jsoref)
* fix: quote ConfigMap data [#116](https://github.com/n42-gateway/charts/pull/116) (wzhiana)
* Update readme for Dual-Stack [#117](https://github.com/n42-gateway/charts/pull/117) (PerilousApricot)

## Fixes (b2)

* fix: panic on nil pointer dereferences when combining `var-namespace` and `redirect-to` configs [#1570](https://github.com/n42-gateway/n42-gateway/pull/1570) (thaniri)
* fix: retry haproxy reload after failures [#1568](https://github.com/n42-gateway/n42-gateway/pull/1568) (thaniri)
* fix: panic on nil pointer dereferences when redirects do not have a corresponding backend [#1571](https://github.com/n42-gateway/n42-gateway/pull/1571) (thaniri)
* fix: don't wipe all node IP statuses on 1 unresolvable node or terminating controller pods [#1559](https://github.com/n42-gateway/n42-gateway/pull/1559) (haydn-j-evans)
* fix: wait reload detection on external haproxy [#1565](https://github.com/n42-gateway/n42-gateway/pull/1565) (jcmoraisjr)
* fix: sync all address status after a failed reconciliation [#1567](https://github.com/n42-gateway/n42-gateway/pull/1567) (thaniri)
* update go from 1.27.2 to 1.27.3 to fix CVE-2026-111943 [#1574](https://github.com/n42-gateway/n42-gateway/pull/1574) (thaniri)

# v0.17.0-beta.1

## Reference (b1)

* Release date: `2026-10-15`
* Helm chart: `--version 0.17.0-beta.1 --devel`
* Image (GHCR): `ghcr.io/n42-gateway/n42-gateway:v0.17.0-beta.1`
* Image (Quay): `quay.io/n42-gateway/n42-gateway:v0.17.0-beta.1`
* Embedded HAProxy version: `3.0.29`
* GitHub release: `https://github.com/n42-gateway/n42-gateway/releases/tag/v0.17.0-beta.1`

## Release notes (b1)

This is the first beta version of the v0.17 branch, which brings the following improvement:

- Lola added image signature and attestation, see how it works and how to verify the signature in the [overview page](https://n42-gateway.github.io/v0.17/docs/overview/#signatures-and-attestations).

Some issues were addressed:

- Updated Go and N42 Gateway dependencies, which fixes known vulnerabilities.
- Alexander fixed the desired name of an endpoint in the in-memory model, in case of a failed `set server <backend/server> name` command.
- Pranay reported and fixed the premature shutdown of the session controller uses to drop frontend sessions in the `close-sessions-duration` functionality, leading to the remaining sessions to be dropped only when the old HAProxy instance is stopped; now the controller session is preserved.
- Dahopem reported that a misconfigured basic auth was incorrectly allowing requests; now a misconfigured endpoint always return 403.
- HD reported that a backend rule, like rewrite-target, does not apply on alias hostname if the backend handles requests from more than one ingress; now alias are added in the backend rules along with the main hostname.
- Mickeyrourkeske reported that the redirect from root path applied on a wildcard hostname was being incorrectly applied on overlapping hostnames without that configuration; now the redirect from root is only applied if properly configured in the hostname.
- Andrej reported and fixed the health-check port of an endpoint, it was not being updated when service-upstream switches to true and the service port is not the same as the targetPort; now the health-check port is correctly updated to the listening port of the endpoint.

Dependencies:

- embedded haproxy from 3.0.27 to 3.0.29
- client-go from v0.37.0 to v0.37.1
- go from 1.26.8 to 1.27.2

## Improvements (b1)

New features and improvements since `v0.17.0-alpha.3`:

* Bump sigs.k8s.io/controller-runtime from 0.24.1 to 0.25.1 [#1537](https://github.com/n42-gateway/n42-gateway/pull/1537) (dependabot[bot])
* Bump k8s.io/client-go from 0.37.0 to 0.37.1 [#1546](https://github.com/n42-gateway/n42-gateway/pull/1546) (dependabot[bot])
* test: improve dynamic update e2e [#1549](https://github.com/n42-gateway/n42-gateway/pull/1549) (jcmoraisjr)
* test: fix e2e timeout to reduce flakiness [#1551](https://github.com/n42-gateway/n42-gateway/pull/1551) (jcmoraisjr)
* Bump sigs.k8s.io/controller-runtime from 0.25.1 to 0.25.2 [#1553](https://github.com/n42-gateway/n42-gateway/pull/1553) (dependabot[bot])
* ci(image): sign images with cosign keyless signing [#1554](https://github.com/n42-gateway/n42-gateway/pull/1554) (spnngl)
* bump dependencies [e72d9a4](https://github.com/n42-gateway/n42-gateway/commit/e72d9a43c5d9ef43f11cc9412d493d416cdf44db) (Joao Morais)
* bump go from 1.26.8 to 1.27.2 [0e542b3](https://github.com/n42-gateway/n42-gateway/commit/0e542b366a37dee5a502ba82be3f650192d1832b) (Joao Morais)
* bump embedded haproxy from 3.0.27 to 3.0.29 [4298c7c](https://github.com/n42-gateway/n42-gateway/commit/4298c7c7fc0cf3b15868f74c108f6849b485baec) (Joao Morais)

## Fixes (b1)

* fix: stale server name when runtime rename fails [#1543](https://github.com/n42-gateway/n42-gateway/pull/1543) (alexanderstephan)
* Do not shutdown the controller's own connection when shedding sessions [#1535](https://github.com/n42-gateway/n42-gateway/pull/1535) (pranaybm)
* fix: deny request on misconfigured basic auth [#1542](https://github.com/n42-gateway/n42-gateway/pull/1542) (jcmoraisjr)
* fix: add alias part of backend match [#1550](https://github.com/n42-gateway/n42-gateway/pull/1550) (jcmoraisjr)
* fix: ensure root redirect does not overlap [#1541](https://github.com/n42-gateway/n42-gateway/pull/1541) (jcmoraisjr)
* fix: dynamic health check port updates [#1547](https://github.com/n42-gateway/n42-gateway/pull/1547) (andrejbaran/jcmoraisjr)
* fix: split backend ACL when only alias differ [#1556](https://github.com/n42-gateway/n42-gateway/pull/1556) (jcmoraisjr)

# v0.17.0-alpha.3

## Reference (a3)

* Release date: `2026-09-16`
* Helm chart: `--version 0.17.0-alpha.3 --devel`
* Image (GHCR): `ghcr.io/n42-gateway/n42-gateway:v0.17.0-alpha.3`
* Image (Quay): `quay.io/n42-gateway/n42-gateway:v0.17.0-alpha.3`
* Embedded HAProxy version: `3.0.27`
* GitHub release: `https://github.com/n42-gateway/n42-gateway/releases/tag/v0.17.0-alpha.3`

## Release notes (a3)

This is the third tag of the v0.17 branch, which brings a major update:

- Branding changed from HAProxy Ingress to N42 Gateway. This update impacts new deployments. The [migration guide](https://n42-gateway.github.io/v0.17/docs/migration-guide/) covers some upgrade scenarios, with or without backward compatibility, with or without high availability.

Some other notable features or improvements were added:

- New `--full-controller-name` and `--configuration-class` command-line options help to migrate from HAProxy Ingress without breaking backward compatibility.
- Christian added a controller-runtime configuration that strips managed fields from the cached objects, which reduces memory usage.
- hayden added enforcement mode configuration keys, allowing to configure distinct responses on allow and deny lists. [doc](https://n42-gateway.github.io/v0.17/docs/configuration/keys/#allowlist).
- Alexander added a new configuration key, which performs backend server rename on dynamic scaling using pre-allocated slots and naming as `IP` or `POD`. This option requires HAProxy 3.5 dev2 or newer. [doc](https://n42-gateway.github.io/v0.17/docs/configuration/keys/#backend-server-naming).

Some fixes were also merged:

- A number of CVEs from Go's stdlib and N42 Gateway dependencies.
- Arthur reported and fixed the repopulation of the IP address on Ingress and Gateway status when a single replica looses the leader election.
- CodeOpsAI fixed a missing permission on the close issue scheduler.
- Christian found the source of a race in the test code and reenabled the `-race` command-line option in the test run.
- Silvio fixed the rendering of a link in the home page.

Dependencies:

- embedded haproxy from 3.0.23 to 3.0.27
- client-go from v0.36.1 to v0.37.0
- go from 1.26.3 to 1.26.8

## Improvements (a3)

New features and improvements since `v0.17.0-alpha.2`:

* Bump golang.org/x/crypto from 0.51.0 to 0.52.0 [#1484](https://github.com/n42-gateway/n42-gateway/pull/1484) (dependabot[bot])
* add full controller name command-line option [#1487](https://github.com/n42-gateway/n42-gateway/pull/1487) (jcmoraisjr)
  * Command-line options:
    * [`--full-controller-name`](https://n42-gateway.github.io/v0.17/docs/configuration/command-line/#ingress-class)
* Bump golang.org/x/crypto from 0.52.0 to 0.53.0 [#1489](https://github.com/n42-gateway/n42-gateway/pull/1489) (dependabot[bot])
* Bump actions/setup-go from 6 to 7 [#1504](https://github.com/n42-gateway/n42-gateway/pull/1504) (dependabot[bot])
* Bump actions/stale from 10 to 11 [#1510](https://github.com/n42-gateway/n42-gateway/pull/1510) (dependabot[bot])
* Bump k8s.io/client-go from 0.36.1 to 0.36.3 [#1507](https://github.com/n42-gateway/n42-gateway/pull/1507) (dependabot[bot])
* Bump github.com/go-logr/logr from 1.4.3 to 1.4.4 [#1505](https://github.com/n42-gateway/n42-gateway/pull/1505) (dependabot[bot])
* Bump golang.org/x/crypto from 0.53.0 to 0.55.0 [#1502](https://github.com/n42-gateway/n42-gateway/pull/1502) (dependabot[bot])
* Bump sigs.k8s.io/gateway-api from 1.5.1 to 1.6.1 [#1508](https://github.com/n42-gateway/n42-gateway/pull/1508) (dependabot[bot])
* Bump github.com/prometheus/client_golang from 1.23.2 to 1.24.1 [#1514](https://github.com/n42-gateway/n42-gateway/pull/1514) (dependabot[bot])
* Bump github.com/stretchr/testify from 1.11.1 to 1.12.0 [#1515](https://github.com/n42-gateway/n42-gateway/pull/1515) (dependabot[bot])
* Bump k8s.io/client-go from 0.36.3 to 0.36.4 [#1516](https://github.com/n42-gateway/n42-gateway/pull/1516) (dependabot[bot])
* Bump github.com/stretchr/testify from 1.12.0 to 1.12.1 [#1517](https://github.com/n42-gateway/n42-gateway/pull/1517) (dependabot[bot])
* N42 Gateway branding - Step 1/2 [#1523](https://github.com/n42-gateway/n42-gateway/pull/1523) (jcmoraisjr)
* Strip managed fields from cached objects [#1526](https://github.com/n42-gateway/n42-gateway/pull/1526) (Garfield96)
* Add configuration class command-line option [#1527](https://github.com/n42-gateway/n42-gateway/pull/1527) (jcmoraisjr)
  * Command-line options:
    * [`--configuration-class`](https://n42-gateway.github.io/v0.17/docs/configuration/command-line/#configuration-class)
* Enforcement mode for configuring either (default) deny/403 behavior, reject, or the silent-drop behavior like WAF [#1512](https://github.com/n42-gateway/n42-gateway/pull/1512) (onelapahead)
  * Configuration keys:
    * [`allowlist-enforcement-mode`](https://n42-gateway.github.io/v0.17/docs/configuration/keys/#allowlist)
    * [`denylist-enforcement-mode`](https://n42-gateway.github.io/v0.17/docs/configuration/keys/#allowlist)
* Bump k8s.io/client-go from 0.36.4 to 0.37.0 [#1521](https://github.com/n42-gateway/n42-gateway/pull/1521) (dependabot[bot])
* Make server rename part of dynamic updates [#1481](https://github.com/n42-gateway/n42-gateway/pull/1481) (alexanderstephan)
  * Configuration keys:
    * [`backend-server-rename`](https://n42-gateway.github.io/v0.17/docs/configuration/keys/#backend-server-naming)
* N42 Gateway branding - Step 2/2 [#1528](https://github.com/n42-gateway/n42-gateway/pull/1528) (jcmoraisjr)
* Bump golang.org/x/crypto from 0.55.0 to 0.57.0 [#1533](https://github.com/n42-gateway/n42-gateway/pull/1533) (dependabot[bot])
* exercise the new image hub credentials [88f2c59](https://github.com/n42-gateway/n42-gateway/commit/88f2c59707716ce0fd0bc7019d88eed2191e73f4) (Joao Morais)
* bump go from 1.26.3 to 1.26.8 [0a209a4](https://github.com/n42-gateway/n42-gateway/commit/0a209a47f25457e32d09be383435741ee71f55d4) (Joao Morais)
* bump haproxy from 3.0.23 to 3.0.27 [ce38468](https://github.com/n42-gateway/n42-gateway/commit/ce3846848e7862d14590b6b518e9341311f73f62) (Joao Morais)
* bump dependencies [404a62f](https://github.com/n42-gateway/n42-gateway/commit/404a62f85f62f3923060b806fb7c7a286c56bed7) (Joao Morais)

Chart improvements since `v0.17.0-alpha.2`:

* N42 Gateway branding [#118](https://github.com/n42-gateway/charts/pull/118) (jcmoraisjr)

## Fixes (a3)

* Fix not rendered markdown [#1480](https://github.com/n42-gateway/n42-gateway/pull/1480) (killermoehre)
* fix: repopulate ingress status after leader re-acquisition [#1486](https://github.com/n42-gateway/n42-gateway/pull/1486) (arthlr)
* Fix permissions-missing in closeissues.yaml [#1498](https://github.com/n42-gateway/n42-gateway/pull/1498) (CodeOpsAI)
* Fix data race in TestHAProxyProcsLoop and enable -race flag for tests [#1525](https://github.com/n42-gateway/n42-gateway/pull/1525) (Garfield96)
* fix ghcr authentication [4b52fab](https://github.com/n42-gateway/n42-gateway/commit/4b52fab2f1d55c76b0b655f081f602c89c8d374e) (Joao Morais)

# v0.17.0-alpha.2

## Reference (a2)

* Release date: `2026-05-17`
* Helm chart: `--version 0.17.0-alpha.2 --devel`
* Image (Quay): `quay.io/jcmoraisjr/haproxy-ingress:v0.17.0-alpha.2`
* Image (Docker Hub): `docker.io/jcmoraisjr/haproxy-ingress:v0.17.0-alpha.2`
* Embedded HAProxy version: `3.0.23`
* GitHub release: `https://github.com/jcmoraisjr/haproxy-ingress/releases/tag/v0.17.0-alpha.2`

## Release notes (a2)

This is the second tag of the v0.17 branch, which brings some new features:

- Ian changed the image build in a way it cross-compile to the target platform, from the build one. This change makes the image generation lightning fast: image build time decreased from more than 1 hour to about 5 minutes.
- Added `--watch-ingress` command-line option, allowing to fully disable Ingress API watch and parsing.
- Ian configured all the writable folders as emptyDir, which makes the controller to work on containers having read only file system.
- Lola added VPA (VerticalPodAutoscaler) configuration option.

A number of fixes were also merged, most of them already reported on v0.16 release:

- Bjørn reported and fixed a frontend name matching issue on v0.17. If any of the hosts use ssl-passthrough, paths scoped configurations fail to match if the match applies only on some paths of a backend. This issue was introduced on the new multi frontends: the frontend name now comes from the configuration, instead of hardcoded, and the configuration didn't cover the ssl-passthrough naming.
- Gabriel reported a backend leak issue that can potentially consume all the internal port numbers used by external authentication. This leak only happens on DNS based backends used by http and https protos, and only when the addresses behind the DNS use to change - e.g. using https://somesvc.somenamespace.svc from a headless service, the IP addresses will change whenever the pods behind that service scales.
- Updating base image and Go, which fixes a number of reported CVEs on OS libraries and Go's stdlib.
- Nadia reported that external authentication, if placed in the frontend via `auth-external-placement` configuration key, uses exact path match despite of the path configuration. Backend placed configuration (the default placement) does not have this problem. It is recommended to update HAProxy Ingress asap if you use external authentication placed in the frontend.
- Florian reported that idle metric collector can crash the controller if haproxy eventually reports more than 100 on its metric. This happens because the controller did not check the boundaries and a counter metric would become negative, making Prometheus client to crash. See also https://github.com/haproxy/haproxy/issues/3339.
- A race can happen in the controller start using master-worker mode, when checking if the master socket is already available. In case of an error reading the socket, the controller checks its presence, returning the original error if it was created in this time frame and was found. This behavior makes the controller delay 30 extra seconds to become ready.
- Nadia reported and fixed a case-sensitive match in external authentication header match, which is expected to be case-insensitive.
- Ian reported and fixed the starting user configured in the controller image, changing from the `haproxy` name to its UID `99`. The UID continues the same, but not using the name allows to configure the container runtime to run as non root without the need to specify an UID.
- Logan reported that a PDB resource was always being created despite of being configured, this happened because chart was comparing the `maxUnavailable` to a declared zero, which is also the value when it is not configured.
- The service account is now configured only in the controller container for security reasons, sidecar containers does not have the service account anymore.

Dependencies:

- embedded haproxy from 3.0.18 to 3.0.23
- client-go from v0.35.2 to v0.36.1
- controller-runtime from v0.23.3 to v0.24.1
- go from 1.26.1 to 1.26.3

## Improvements (a2)

New features and improvements since `v0.17.0-alpha.1`:

* Always run `go build` on the BUILDPLATFORM architecture [#1434](https://github.com/jcmoraisjr/haproxy-ingress/pull/1434) (ianroberts)
* update metrics page and dashboard [#1435](https://github.com/jcmoraisjr/haproxy-ingress/pull/1435) (jcmoraisjr)
* Bump k8s.io/client-go from 0.35.2 to 0.35.3 [#1440](https://github.com/jcmoraisjr/haproxy-ingress/pull/1440) (dependabot[bot])
* Bump golang.org/x/crypto from 0.49.0 to 0.50.0 [#1449](https://github.com/jcmoraisjr/haproxy-ingress/pull/1449) (dependabot[bot])
* Bump k8s.io/client-go from 0.35.3 to 0.35.4 [#1454](https://github.com/jcmoraisjr/haproxy-ingress/pull/1454) (dependabot[bot])
* doc: fix default value for watch gateway [#1457](https://github.com/jcmoraisjr/haproxy-ingress/pull/1457) (jcmoraisjr)
* fail initialization if the discovery client fails [#1458](https://github.com/jcmoraisjr/haproxy-ingress/pull/1458) (jcmoraisjr)
* start decoupling global and ingress converters [#1459](https://github.com/jcmoraisjr/haproxy-ingress/pull/1459) (jcmoraisjr)
* Bump k8s.io/client-go from 0.35.4 to 0.36.0 [#1463](https://github.com/jcmoraisjr/haproxy-ingress/pull/1463) (dependabot[bot])
* pin dependencies from makefile [#1467](https://github.com/jcmoraisjr/haproxy-ingress/pull/1467) (jcmoraisjr)
* add watch-ingress command line option [#1460](https://github.com/jcmoraisjr/haproxy-ingress/pull/1460) (jcmoraisjr)
  * Command-line options:
    * [`--watch-ingress`](https://haproxy-ingress.github.io/v0.17/docs/configuration/command-line/#watch-ingress)
* add ip mode command-line option [#1466](https://github.com/jcmoraisjr/haproxy-ingress/pull/1466) (jcmoraisjr)
  * Command-line options:
    * [`--ip-mode`](https://haproxy-ingress.github.io/v0.17/docs/configuration/command-line/#ip-mode)
* add build image step in build workflow [#1442](https://github.com/jcmoraisjr/haproxy-ingress/pull/1442) (jcmoraisjr)
* delay test of image build [#1477](https://github.com/jcmoraisjr/haproxy-ingress/pull/1477) (jcmoraisjr)
* Bump sigs.k8s.io/controller-runtime from 0.23.1-0.20260424122448-c8b4b9d61fbd to 0.24.1 [#1474](https://github.com/jcmoraisjr/haproxy-ingress/pull/1474) (dependabot[bot])
* Bump go.uber.org/zap from 1.27.1 to 1.28.0 [#1475](https://github.com/jcmoraisjr/haproxy-ingress/pull/1475) (dependabot[bot])
* Bump golang.org/x/crypto from 0.50.0 to 0.51.0 [#1476](https://github.com/jcmoraisjr/haproxy-ingress/pull/1476) (dependabot[bot])
* docs: fix watch-ingress entry [c5b5e97](https://github.com/jcmoraisjr/haproxy-ingress/commit/c5b5e97fa897fafa3183f1caf9ee52b3ebcc5d2b) (Joao Morais)
* bump embedded haproxy from 3.0.18 to 3.0.23 [7199d7b](https://github.com/jcmoraisjr/haproxy-ingress/commit/7199d7be3f920acf42aa3e36f230b5d2f721cd2d) (Joao Morais)
* bump go from 1.26.1 to 1.26.3 [b9a6519](https://github.com/jcmoraisjr/haproxy-ingress/commit/b9a6519a1d0518cc30507423d03c3d0ca9d1e47b) (Joao Morais)
* bump client-go from v0.36.0. to v0.36.1 [5d4a598](https://github.com/jcmoraisjr/haproxy-ingress/commit/5d4a59879eb3c9fa6289bbf3317206ed0754df87) (Joao Morais)

Chart improvements since `v0.17.0-alpha.1`:

* feat: always mount writeable folders from emptyDir [#106](https://github.com/haproxy-ingress/charts/pull/106) (ianroberts)
* feat: add VerticalPodAutoscaler resource for controller [#107](https://github.com/haproxy-ingress/charts/pull/107) (spnngl)
* create pdb only if max unavailable is defined [#108](https://github.com/haproxy-ingress/charts/pull/108) (jcmoraisjr)
* manually mount sa only in controller pod [#109](https://github.com/haproxy-ingress/charts/pull/109) (jcmoraisjr)

## Fixes (a2)

* Use numeric USER in Dockerfile [#1431](https://github.com/jcmoraisjr/haproxy-ingress/pull/1431) (ianroberts)
* match sni using single dns label [#1436](https://github.com/jcmoraisjr/haproxy-ingress/pull/1436) (jcmoraisjr)
* fix HTTPS frontend name mismatch breaking backend pathID matching [#1433](https://github.com/jcmoraisjr/haproxy-ingress/pull/1433) (abh)
* convert user-provided auth external header names to lowercase [#1429](https://github.com/jcmoraisjr/haproxy-ingress/pull/1429) (nadiamoe)
* add tracking for http based auth backends [#1462](https://github.com/jcmoraisjr/haproxy-ingress/pull/1462) (jcmoraisjr)
* parameterize the eventually timeout and interval [#1468](https://github.com/jcmoraisjr/haproxy-ingress/pull/1468) (jcmoraisjr)
* adding boundary in the idle_pct metric [#1456](https://github.com/jcmoraisjr/haproxy-ingress/pull/1456) (jcmoraisjr)
* fix ip address parsing for ip mode [#1472](https://github.com/jcmoraisjr/haproxy-ingress/pull/1472) (jcmoraisjr)
* fix request match on frontend based external auth [#1470](https://github.com/jcmoraisjr/haproxy-ingress/pull/1470) (jcmoraisjr)
* fix race checking if haproxy socket is missing [#1471](https://github.com/jcmoraisjr/haproxy-ingress/pull/1471) (jcmoraisjr)

# v0.17.0-alpha.1

## Reference (a1)

* Release date: `2026-03-15`
* Helm chart: `--version 0.17.0-alpha.1 --devel`
* Image (Quay): `quay.io/jcmoraisjr/haproxy-ingress:v0.17.0-alpha.1`
* Image (Docker Hub): `docker.io/jcmoraisjr/haproxy-ingress:v0.17.0-alpha.1`
* Embedded HAProxy version: `3.0.18`
* GitHub release: `https://github.com/jcmoraisjr/haproxy-ingress/releases/tag/v0.17.0-alpha.1`

## Release notes (a1)

This is the first tag of the v0.17 branch, which brings a number of new features:

* Embedded HAProxy version updated from 2.8 to 3.0. We always upgrade HAProxy to the next minor, non EOL version on every new minor version of HAProxy Ingress. Note also that the HAProxy version can be easily changed using external deployment. See the [external deployment documentation](https://haproxy-ingress.github.io/v0.17/docs/examples/external-haproxy/).
* This is the first release to reach Gateway API compliance. HAProxy Ingress implements all core and some extended features of HTTPRoute and TLSRoute. TCPRoute is also supported, however Gateway API does not have compliance tests for this API yet.
* Multiple HTTP and HTTPS ports can be configured at the same time, their hostnames and paths don't conflict each other. This is a trivial configuration on Gateway API, and uses annotations to reach the same behavior on Ingress API. Read more about configurable listening port via Ingress API in the [HTTP Frontends configuration keys documentation](https://haproxy-ingress.github.io/v0.17/docs/configuration/keys/#http-frontends).
* Use the `add server` and `del server` API calls to scale backend server replicas. This new implementation not only avoids the need of pre allocated slots, but also uses the correct server name despite how the backend server name is configured. Read more about the new dynamic update in the new [Dynamic Scaling documentation](https://haproxy-ingress.github.io/v0.17/docs/configuration/keys/#dynamic-scaling).

There are some known breaking changes since v0.16, see the [upgrade notes](#upgrade-notes) section in this changelog. We should have at least one other alpha/snapshot release, and we will report any new breaking changes on its release notes in the case it happens.

Dependencies:

- embedded haproxy from 2.8.16 to 3.0.18
- client-go from v0.34.1 to v0.35.2
- controller-runtime from v0.22.3 to v0.23.3
- go from 1.25.3 to 1.26.1

## Improvements (a1)

New features and improvements since `v0.16`:

* configure more than one http(s) ports [#1295](https://github.com/jcmoraisjr/haproxy-ingress/pull/1295) (jcmoraisjr)
* update haproxy from 2.8.16 to 3.0.12 [#1313](https://github.com/jcmoraisjr/haproxy-ingress/pull/1313) (jcmoraisjr)
* Spelling [#1321](https://github.com/jcmoraisjr/haproxy-ingress/pull/1321) (jsoref)
* Bump golangci/golangci-lint-action from 7 to 9 [#1317](https://github.com/jcmoraisjr/haproxy-ingress/pull/1317) (dependabot[bot])
* Bump sigs.k8s.io/controller-runtime from 0.22.3 to 0.22.4 [#1315](https://github.com/jcmoraisjr/haproxy-ingress/pull/1315) (dependabot[bot])
* Bump golang.org/x/sync from 0.17.0 to 0.18.0 [#1316](https://github.com/jcmoraisjr/haproxy-ingress/pull/1316) (dependabot[bot])
* Bump golang.org/x/crypto from 0.43.0 to 0.44.0 [#1320](https://github.com/jcmoraisjr/haproxy-ingress/pull/1320) (dependabot[bot])
* Bump k8s.io/client-go from 0.34.1 to 0.34.2 [#1319](https://github.com/jcmoraisjr/haproxy-ingress/pull/1319) (dependabot[bot])
* Bump golang.org/x/crypto from 0.44.0 to 0.45.0 [#1322](https://github.com/jcmoraisjr/haproxy-ingress/pull/1322) (dependabot[bot])
* Add check-spelling v0.0.25 [#1323](https://github.com/jcmoraisjr/haproxy-ingress/pull/1323) (jsoref)
* add http-ports-local config for http(s) port override [#1314](https://github.com/jcmoraisjr/haproxy-ingress/pull/1314) (jcmoraisjr)
* Bump go.uber.org/zap from 1.27.0 to 1.27.1 [#1324](https://github.com/jcmoraisjr/haproxy-ingress/pull/1324) (dependabot[bot])
* Bump actions/checkout from 5 to 6 [#1325](https://github.com/jcmoraisjr/haproxy-ingress/pull/1325) (dependabot[bot])
* update gateway api from v1.0.0 to v1.4.0 [#1326](https://github.com/jcmoraisjr/haproxy-ingress/pull/1326) (jcmoraisjr)
* move gateway api version check to the cache [#1329](https://github.com/jcmoraisjr/haproxy-ingress/pull/1329) (jcmoraisjr)
* make status update synchronous [#1330](https://github.com/jcmoraisjr/haproxy-ingress/pull/1330) (jcmoraisjr)
* add custom status response backend [#1332](https://github.com/jcmoraisjr/haproxy-ingress/pull/1332) (jcmoraisjr)
* add gateway status update [#1333](https://github.com/jcmoraisjr/haproxy-ingress/pull/1333) (jcmoraisjr)
* drop apiserver dependency [#1336](https://github.com/jcmoraisjr/haproxy-ingress/pull/1336) (jcmoraisjr)
* Bump golang.org/x/sync from 0.18.0 to 0.19.0 [#1337](https://github.com/jcmoraisjr/haproxy-ingress/pull/1337) (dependabot[bot])
* Bump golang.org/x/crypto from 0.45.0 to 0.46.0 [#1338](https://github.com/jcmoraisjr/haproxy-ingress/pull/1338) (dependabot[bot])
* add http passthrough config keys [#1340](https://github.com/jcmoraisjr/haproxy-ingress/pull/1340) (jcmoraisjr)
  * Configuration keys:
    * [`bind-http-passthrough`](https://haproxy-ingress.github.io/v0.17/docs/configuration/keys/#bind)
    * [`http-passthrough`](https://haproxy-ingress.github.io/v0.17/docs/configuration/keys/#http-passthrough)
    * [`http-passthrough-port`](https://haproxy-ingress.github.io/v0.17/docs/configuration/keys/#http-passthrough)
* add option to always create default frontends [#1342](https://github.com/jcmoraisjr/haproxy-ingress/pull/1342) (jcmoraisjr)
  * Configuration keys:
    * [`create-default-frontends`](https://haproxy-ingress.github.io/v0.17/docs/configuration/keys/#bind-port)
* Bump k8s.io/client-go from 0.34.2 to 0.34.3 [#1347](https://github.com/jcmoraisjr/haproxy-ingress/pull/1347) (dependabot[bot])
* Add connection timeout command-line option [#1348](https://github.com/jcmoraisjr/haproxy-ingress/pull/1348) (jcmoraisjr)
  * Command-line options:
    * [`--connection-timeout`](https://haproxy-ingress.github.io/v0.17/docs/configuration/command-line/#timeout)
* update gateway api crds on integration test [#1344](https://github.com/jcmoraisjr/haproxy-ingress/pull/1344) (jcmoraisjr)
* add custom http frontend config keys [#1341](https://github.com/jcmoraisjr/haproxy-ingress/pull/1341) (jcmoraisjr)
  * Configuration keys:
    * [`allow-local-bind`](https://haproxy-ingress.github.io/v0.17/docs/configuration/keys/#bind)
    * [`http-frontend`](https://haproxy-ingress.github.io/v0.17/docs/configuration/keys/#http-frontends)
    * [`http-frontends`](https://haproxy-ingress.github.io/v0.17/docs/configuration/keys/#http-frontends)
* add reload with websocket connection test [#1349](https://github.com/jcmoraisjr/haproxy-ingress/pull/1349) (jcmoraisjr)
* Bump k8s.io/client-go from 0.34.3 to 0.35.0 [#1352](https://github.com/jcmoraisjr/haproxy-ingress/pull/1352) (dependabot[bot])
* Bump golang.org/x/crypto from 0.46.0 to 0.47.0 [#1358](https://github.com/jcmoraisjr/haproxy-ingress/pull/1358) (dependabot[bot])
* Bump golang.org/x/crypto from 0.47.0 to 0.48.0 [#1368](https://github.com/jcmoraisjr/haproxy-ingress/pull/1368) (dependabot[bot])
* Bump k8s.io/client-go from 0.35.0 to 0.35.1 [#1370](https://github.com/jcmoraisjr/haproxy-ingress/pull/1370) (dependabot[bot])
* configure default backend per host [#1376](https://github.com/jcmoraisjr/haproxy-ingress/pull/1376) (jcmoraisjr)
* add header handling config keys [#1374](https://github.com/jcmoraisjr/haproxy-ingress/pull/1374) (jcmoraisjr)
  * Configuration keys:
    * [`request-add-headers`](https://haproxy-ingress.github.io/v0.17/docs/configuration/keys/#headers)
    * [`request-del-headers`](https://haproxy-ingress.github.io/v0.17/docs/configuration/keys/#headers)
    * [`request-set-headers`](https://haproxy-ingress.github.io/v0.17/docs/configuration/keys/#headers)
    * [`response-add-headers`](https://haproxy-ingress.github.io/v0.17/docs/configuration/keys/#headers)
    * [`response-del-headers`](https://haproxy-ingress.github.io/v0.17/docs/configuration/keys/#headers)
    * [`response-set-headers`](https://haproxy-ingress.github.io/v0.17/docs/configuration/keys/#headers)
* add redirect scheme filter on gateway api [#1375](https://github.com/jcmoraisjr/haproxy-ingress/pull/1375) (jcmoraisjr)
* add cors filter on gateway api [#1377](https://github.com/jcmoraisjr/haproxy-ingress/pull/1377) (jcmoraisjr)
* add header modifier filters on gateway api [#1378](https://github.com/jcmoraisjr/haproxy-ingress/pull/1378) (jcmoraisjr)
* add reference grant support on gateway api [#1379](https://github.com/jcmoraisjr/haproxy-ingress/pull/1379) (jcmoraisjr)
* Bump sigs.k8s.io/controller-runtime from 0.22.4 to 0.23.1 [#1362](https://github.com/jcmoraisjr/haproxy-ingress/pull/1362) (dependabot[bot])
* bump haproxy and k8s versions on integration tests [#1383](https://github.com/jcmoraisjr/haproxy-ingress/pull/1383) (jcmoraisjr)
* improve dynamic update by adding/deleting servers [#1363](https://github.com/jcmoraisjr/haproxy-ingress/pull/1363) (jcmoraisjr)
  * Configuration keys:
    * [`dynamic-scaling`](https://haproxy-ingress.github.io/v0.17/docs/configuration/keys/#dynamic-scaling)
* update gateway api from v1.4.1 to v1.5.0 [#1392](https://github.com/jcmoraisjr/haproxy-ingress/pull/1392) (jcmoraisjr)
* Bump k8s.io/client-go from 0.35.1 to 0.35.2 [#1399](https://github.com/jcmoraisjr/haproxy-ingress/pull/1399) (dependabot[bot])
* remove CORS headers if Origin is not allowed [#1393](https://github.com/jcmoraisjr/haproxy-ingress/pull/1393) (jcmoraisjr)
* Bump k8s.io/klog/v2 from 2.130.1 to 2.140.0 [#1412](https://github.com/jcmoraisjr/haproxy-ingress/pull/1412) (dependabot[bot])
* Bump sigs.k8s.io/controller-runtime from 0.23.1 to 0.23.3 [#1413](https://github.com/jcmoraisjr/haproxy-ingress/pull/1413) (dependabot[bot])
* Bump golang.org/x/sync from 0.19.0 to 0.20.0 [#1414](https://github.com/jcmoraisjr/haproxy-ingress/pull/1414) (dependabot[bot])
* Bump docker/login-action from 3 to 4 [#1415](https://github.com/jcmoraisjr/haproxy-ingress/pull/1415) (dependabot[bot])
* Bump docker/build-push-action from 5 to 7 [#1416](https://github.com/jcmoraisjr/haproxy-ingress/pull/1416) (dependabot[bot])
* Bump docker/setup-qemu-action from 3 to 4 [#1417](https://github.com/jcmoraisjr/haproxy-ingress/pull/1417) (dependabot[bot])
* Bump docker/setup-buildx-action from 2 to 4 [#1418](https://github.com/jcmoraisjr/haproxy-ingress/pull/1418) (dependabot[bot])
* drop misplaced and noop http-server-close option [#1403](https://github.com/jcmoraisjr/haproxy-ingress/pull/1403) (jcmoraisjr)
* improve gateway api doc [#1409](https://github.com/jcmoraisjr/haproxy-ingress/pull/1409) (jcmoraisjr)
* configure CA for requests missing SNI [#1408](https://github.com/jcmoraisjr/haproxy-ingress/pull/1408) (jcmoraisjr)
  * Configuration keys:
    * [`auth-tls-default-secret`](https://haproxy-ingress.github.io/v0.17/docs/configuration/keys/#auth-tls)
* make cors allow header rule more flexible [#1401](https://github.com/jcmoraisjr/haproxy-ingress/pull/1401) (jcmoraisjr)
* add cors headers on proxy generated responses [#1402](https://github.com/jcmoraisjr/haproxy-ingress/pull/1402) (jcmoraisjr)
* remove default certificate for tlsroute api [#1396](https://github.com/jcmoraisjr/haproxy-ingress/pull/1396) (jcmoraisjr)
* Bump embedded haproxy from 3.0.12 to 3.0.18 [#1423](https://github.com/jcmoraisjr/haproxy-ingress/pull/1423) (jcmoraisjr)
* Bump Gateway API from 1.5.0 to 1.5.1 [#1425](https://github.com/jcmoraisjr/haproxy-ingress/pull/1425) (jcmoraisjr)
* Bump dependencies [#1424](https://github.com/jcmoraisjr/haproxy-ingress/pull/1424) (jcmoraisjr)
* Bump go from 1.25.3 to 1.26.1 [#1422](https://github.com/jcmoraisjr/haproxy-ingress/pull/1422) (jcmoraisjr)
* Bump HAProxy doc link from 2.8 to 3.0 [#1426](https://github.com/jcmoraisjr/haproxy-ingress/pull/1426) (jcmoraisjr)
* drop nbproc configuration [#1427](https://github.com/jcmoraisjr/haproxy-ingress/pull/1427) (jcmoraisjr)
* drop htx configuration [#1428](https://github.com/jcmoraisjr/haproxy-ingress/pull/1428) (jcmoraisjr)

Chart improvements since `v0.16`:

* PodDisruptionBudget - Add feature to control PDB via maxUnavailable as well [#95](https://github.com/haproxy-ingress/charts/pull/95) (PerGon)
* Toggle controller service [#99](https://github.com/haproxy-ingress/charts/pull/99) (kozhukalov)
* add list and watch permission to namespace and node apis [#101](https://github.com/haproxy-ingress/charts/pull/101) (jcmoraisjr)
* Do not check k8s version when creating IngressClass [#102](https://github.com/haproxy-ingress/charts/pull/102) (kozhukalov)
* add read access to ReferenceGrant API [#103](https://github.com/haproxy-ingress/charts/pull/103) (jcmoraisjr)
* add daemonset extraHostPorts [#98](https://github.com/haproxy-ingress/charts/pull/98) (bapung)
* add gatewayclass resource [#104](https://github.com/haproxy-ingress/charts/pull/104) (jcmoraisjr)

## Fixes (a1)

* fix full-sync trigger [#1331](https://github.com/jcmoraisjr/haproxy-ingress/pull/1331) (jcmoraisjr)
* fix status update during shutdown [#1335](https://github.com/jcmoraisjr/haproxy-ingress/pull/1335) (jcmoraisjr)
* check if process is the same waiting for reload [#1355](https://github.com/jcmoraisjr/haproxy-ingress/pull/1355) (jcmoraisjr)
* fixes wildcard match for gateway api [#1372](https://github.com/jcmoraisjr/haproxy-ingress/pull/1372) (jcmoraisjr)
* consider http header filter when sorting paths [#1373](https://github.com/jcmoraisjr/haproxy-ingress/pull/1373) (jcmoraisjr)
* fix hostname and certificate handling on gateway api [#1380](https://github.com/jcmoraisjr/haproxy-ingress/pull/1380) (jcmoraisjr)
* fix: report all node IPs in status for dual-stack support [#1381](https://github.com/jcmoraisjr/haproxy-ingress/pull/1381) (mia-mouret)
* fix: move logic to capture request origin header earlier [#1385](https://github.com/jcmoraisjr/haproxy-ingress/pull/1385) (ianroberts)
* Reflect back request origin when credentials enabled [#1389](https://github.com/jcmoraisjr/haproxy-ingress/pull/1389) (ianroberts)
* fix response error if proto is not http or https [#1395](https://github.com/jcmoraisjr/haproxy-ingress/pull/1395) (jcmoraisjr)
* skip invalid route and proto ref in gateway api [#1394](https://github.com/jcmoraisjr/haproxy-ingress/pull/1394) (jcmoraisjr)
* fix cors default origin on ingress api [#1400](https://github.com/jcmoraisjr/haproxy-ingress/pull/1400) (jcmoraisjr)
* fix missing apis on gateway api standard channel [#1410](https://github.com/jcmoraisjr/haproxy-ingress/pull/1410) (jcmoraisjr)
* fix server state file generation [#1404](https://github.com/jcmoraisjr/haproxy-ingress/pull/1404) (jcmoraisjr)
* improve validation of PEM data [#1405](https://github.com/jcmoraisjr/haproxy-ingress/pull/1405) (jcmoraisjr)
* fix rewrite path handling for regex paths [#1411](https://github.com/jcmoraisjr/haproxy-ingress/pull/1411) (jcmoraisjr)
