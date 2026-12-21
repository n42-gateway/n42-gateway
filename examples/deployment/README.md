# Deploying HAProxy Ingress Controller

If you don't have a Kubernetes cluster, please refer to [Setup cluster](/examples/setup-cluster.md)
for instructions on how to create a new one.

## Prerequisites

If you have another Ingress controller deployed, you will need to make sure your
Ingress resources target exactly one Ingress controller by specifying the
[ingress.class](/examples/PREREQUISITES.md#ingress-class) annotation as
`haproxy`.

This document has also the following prerequisites:

* Create a [TLS secret](/examples/PREREQUISITES.md#tls-certificates) named `tls-secret` to be used as default TLS certificate within the same namespace you will deploy the ingress-controller
* Optional: deploy a web app for testing

Create the ingress-controller namespace:

```console
kubectl create ns ingress-controller
```

Creating the TLS secret:

```console
$ openssl req \
  -x509 -newkey rsa:2048 -nodes -days 365 \
  -keyout tls.key -out tls.crt -subj '/CN=localhost'
$ kubectl --namespace ingress-controller create secret tls tls-secret --cert=tls.crt --key=tls.key
$ rm -v tls.crt tls.key
```

The optional web app can be created as follow:

```console
$ kubectl run http-svc \
  --namespace=ingress-controller \
  --image=gcr.io/google_containers/echoserver:1.3 \
  --port=8080 \
  --replicas=1 \
  --expose
```

## Controller

Create a `values.yaml` file:

```yaml
controller:
  ingressClass: haproxy
  extraArgs:
    default-ssl-certificate: ingress-controller/tls-secret
    watch-ingress-without-class: "true"
  service:
    type: NodePort
    externalTrafficPolicy: Cluster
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

Use `controller.config` to provide global or default configuration like timeouts,
SSL/TLS settings, a syslog service endpoint and so on. Change `values.yaml` and
run the same `helm upgrade` command to apply a new configuration on a running
controller. See the [list of supported options](https://n42-gateway.github.io/docs/configuration/keys/).

Check if the controller was successfully deployed:

```console
$ kubectl --namespace=ingress-controller get pod -w
NAME                                               READY     STATUS    RESTARTS   AGE
n42-gateway-2556761959-tv20k                       1/1       Running   0          12s
n42-n42-gateway-default-backend-1110790216-gqr61   1/1       Running   0          12s
^C
```

## Testing

From now the optional web app should be deployed. Deploy an ingress resource to expose this app:

```console
$ kubectl --namespace=ingress-controller create -f - <<EOF
apiVersion: networking.k8s.io/v1
kind: Ingress
metadata:
  name: app
spec:
  rules:
  - host: foo.bar
    http:
      paths:
      - path: /
        pathType: Prefix
        backend:
          service:
            name: http-svc
            port:
              number: 8080
EOF
```

Find the node port of the controller service:

```console
$ kubectl --namespace=ingress-controller get svc/n42-gateway -oyaml
```

Look for `nodePort` field next to `port: 80`.

Change below `172.17.4.99` to the host's IP and `30876` to the `nodePort`:

```console
$ curl -i 172.17.4.99:30876
HTTP/1.1 404 Not Found
Date: Mon, 05 Feb 2017 22:59:36 GMT
Content-Length: 21
Content-Type: text/plain; charset=utf-8

default backend - 404
```

Using default backend because host was not found.

Now try to send a header:

```console
$ curl -i 172.17.4.99:30876 -H 'Host: foo.bar'
HTTP/1.1 200 OK
Server: nginx/1.9.11
Date: Mon, 05 Feb 2017 23:00:33 GMT
Content-Type: text/plain
Transfer-Encoding: chunked

CLIENT VALUES:
client_address=10.2.18.5
command=GET
real path=/
query=nil
request_version=1.1
request_uri=http://foo.bar:8080/
...
```

## Troubleshooting

If you have any problem, check logs and events of the N42 Gateway POD:

```console
$ kubectl --namespace=ingress-controller get pod -l app.kubernetes.io/name=n42-gateway
NAME                           READY     STATUS    RESTARTS   AGE
n42-gateway-2556761959-tv20k   1/1       Running   0          9m
...

$ kubectl --namespace=ingress-controller logs -l app.kubernetes.io/name=n42-gateway
$ kubectl --namespace=ingress-controller describe pod -l app.kubernetes.io/name=n42-gateway
```
