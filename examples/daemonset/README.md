# Haproxy Ingress DaemonSet

In some cases, the Ingress controller will be required to be run at all the nodes in cluster. Using [DaemonSet](https://kubernetes.io/docs/concepts/workloads/controllers/daemonset/) can achieve this requirement.

## Prerequisites

If you have another Ingress controller deployed, you will need to make sure your
Ingress resources target exactly one Ingress controller by specifying the
[ingress.class](/examples/PREREQUISITES.md#ingress-class) annotation as
`haproxy`.

This document has also the following prerequisites:

* Create a [TLS secret](/examples/PREREQUISITES.md#tls-certificates) named `tls-secret` to be used as default TLS certificate.  Here we're assuming you're using the namespace `ìngress-controller`, but it must be changed to reflect your environment.

Create the ingress-controller namespace:

```console
$ kubectl create ns ingress-controller
```

Creating the TLS secret:

```console
$ openssl req \
  -x509 -newkey rsa:2048 -nodes -days 365 \
  -keyout tls.key -out tls.crt -subj '/CN=localhost'
$ kubectl create secret tls tls-secret --cert=tls.crt --key=tls.key -n ingress-controller
$ rm -v tls.crt tls.key
```

## Ingress DaemonSet

Create a `values.yaml` file:

```yaml
controller:
  kind: DaemonSet
  daemonset:
    useHostPort: true
  ingressClass: haproxy
  extraArgs:
    default-ssl-certificate: ingress-controller/tls-secret
    watch-ingress-without-class: "true"
  service:
    type: ClusterIP
defaultBackend:
  enabled: true
```

Install the N42 Gateway [Helm chart](https://github.com/n42-gateway/charts/blob/release-0.17/n42-gateway/README.md):

```console
$ helm repo add n42 https://n42-gateway.github.io/charts
$ helm upgrade n42 n42/n42-gateway \
  --install \
  --create-namespace --namespace ingress-controller \
  --version 0.17.0 \
  -f values.yaml
```

The chart also creates the service account and the RBAC resources that the controller needs.

Check if the controller was successfully deployed:
```console
$ kubectl -n ingress-controller get ds
NAME          DESIRED   CURRENT   READY     UP-TO-DATE   AVAILABLE   NODE SELECTOR   AGE
n42-gateway   2         2         2         2            2           <none>          45s

$ kubectl -n ingress-controller get pods
NAME                                               READY     STATUS    RESTARTS   AGE
n42-gateway-km32x                                  1/1       Running   0          45s
n42-gateway-x7c9p                                  1/1       Running   0          45s
n42-n42-gateway-default-backend-1110790216-q5sb6   1/1       Running   0          45s
```
