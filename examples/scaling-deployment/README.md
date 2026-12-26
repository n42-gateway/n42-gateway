# Deploying multi Haproxy Ingress Controllers

This example aims to demonstrate the Deployment of multi haproxy ingress controllers.

## Prerequisites

If you have another Ingress controller deployed, you will need to make sure your
Ingress resources target exactly one Ingress controller by specifying the
[ingress.class](/examples/PREREQUISITES.md#ingress-class) annotation as
`haproxy`.

This document has also the following prerequisites:

* Create a [TLS secret](/examples/PREREQUISITES.md#tls-certificates) named `tls-secret` to be used as default TLS certificate. Here we're assuming you're using the namespace `ìngress-controller`, but it must be changed to reflect your environment.
* Install the [Kubernetes Metrics Server](https://github.com/kubernetes-sigs/metrics-server#installation). The [HorizontalPodAutoscaler](https://kubernetes.io/docs/concepts/workloads/autoscaling/horizontal-pod-autoscale/) (HPA) reads the CPU usage of the controller from it.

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

## Ingress Deployment

Create a `values.yaml` file:

```yaml
controller:
  autoscaling:
    enabled: true
    minReplicas: 2
    maxReplicas: 5
    targetCPUUtilizationPercentage: 80
  resources:
    requests:
      cpu: 100m
  ingressClass: haproxy
  extraArgs:
    default-ssl-certificate: ingress-controller/tls-secret
    watch-ingress-without-class: "true"
defaultBackend:
  enabled: true
```

The HPA runs from 2 to 5 controllers. It adds controllers when their average CPU usage is above 80% of
the CPU request, and removes them when the usage goes down. Adjust the CPU request to your workload.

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
$ kubectl -n ingress-controller get deployment
NAME                              READY     UP-TO-DATE   AVAILABLE   AGE
n42-gateway                       2/2       2            2           45s
n42-n42-gateway-default-backend   1/1       1            1           45s

$ kubectl -n ingress-controller get pods
NAME                                               READY     STATUS    RESTARTS   AGE
n42-gateway-1779899633-k045t                       1/1       Running   0          45s
n42-gateway-1779899633-mhthv                       1/1       Running   0          45s
n42-n42-gateway-default-backend-1110790216-q5sb6   1/1       Running   0          45s
```

Check if the HPA reads the CPU usage. If `TARGETS` shows `<unknown>` for more than a few minutes, check the Metrics Server:
```console
$ kubectl -n ingress-controller get hpa
NAME          REFERENCE                TARGETS       MINPODS   MAXPODS   REPLICAS   AGE
n42-gateway   Deployment/n42-gateway   cpu: 5%/80%   2         5         2          2m
```
