# k8s-traffic-controller

A Kubernetes controller that splits traffic between clusters with weighted DNS. For each Ingress it writes an [external-dns](https://kubernetes-sigs.github.io/external-dns/latest/docs/sources/crd/) `DNSEndpoint` carrying a Route 53 weight, and external-dns publishes the records. You run one copy per cluster and change one number to move traffic.

Maturity: [Experimental](https://runetes.dev/#maturity). A community fork of [adevinta/k8s-traffic-controller](https://github.com/adevinta/k8s-traffic-controller).

## Prerequisites

In each cluster:

- external-dns with the `DNSEndpoint` CRD installed, running with `--source=crd` against Route 53, with its own `--txt-owner-id`.
- `networking.k8s.io/v1` Ingresses whose load balancer status has a host name.
- Helm, Docker and a registry the cluster can pull from.

## Install

This fork has no release, no chart repository and no image you can pull anonymously. Build and install from a clone. The Dockerfile always builds a `linux/amd64` binary.

```bash
git clone https://github.com/runetes/k8s-traffic-controller.git
cd k8s-traffic-controller
docker build --platform linux/amd64 -t registry.example.com/k8s-traffic-controller:v1 .
docker push registry.example.com/k8s-traffic-controller:v1
helm upgrade --install traffic-controller ./helm-chart/traffic-controller \
  --namespace traffic-controller --create-namespace \
  --set image.fullyQualifiedURL=registry.example.com/k8s-traffic-controller:v1 \
  --set options.clusterName=blue \
  --set options.bindingDomain=example.com \
  --set options.awsRegion=eu-west-1 \
  --set options.awsHealthCheckID=
```

Set every value shown, including the empty health check ID: the chart's defaults are placeholders.

## Example

With the install above, cluster `blue` has weight 100. Annotate an Ingress to give it a share of that weight, from 0 to 100:

```yaml
apiVersion: networking.k8s.io/v1
kind: Ingress
metadata:
  name: shop
  annotations:
    dns.runetes.dev/traffic-weight: "25"
spec:
  rules:
  - host: shop.example.com
    http:
      paths:
      - path: /
        pathType: Prefix
        backend:
          service:
            name: shop
            port:
              number: 80
```

The controller writes a `DNSEndpoint` named `shop` with a `CNAME` for `shop.example.com` to the Ingress load balancer, set identifier `blue` and `aws/weight: "25"`.

- The weight is the cluster weight (as a percentage) times the annotation, rounded up. Without the annotation it is the cluster weight.
- It is 0 when any Service in the Ingress rules has no ready endpoints.
- Route 53 gives each record `weight / sum of weights` for that name. **If all of them are 0, it answers with all equally**, so weight 0 drains a cluster only while another record has a weight above 0.

## Change the cluster weight

The default `fake` backend takes the weight from `options.initialWeight`: redeploy to change it. With `dynamoDB`, you change a table row.

```bash
aws cloudformation deploy \
  --template-file cfn/k8s-traffic-controller/templates/dynamodb.yaml \
  --stack-name k8s-traffic-controller-table --capabilities CAPABILITY_IAM
```

Give the pod AWS credentials allowing `dynamodb:GetItem` and `dynamodb:UpdateItem` on the table, and add `--set options.backendType=dynamoDB` (case-sensitive) to the Helm command. Then:

```bash
aws dynamodb update-item --table-name k8s-traffic-controller \
  --key '{"ClusterName":{"S":"blue"}}' \
  --update-expression "SET DesiredWeight = :d" \
  --expression-attribute-values '{":d":{"N":"80"}}'
```

The controller picks it up within 20 seconds and writes `CurrentWeight` back to the row. A missing row is created from `initialWeight`; an existing row wins over it.

## Configure

| Chart value | Default | Effect |
|---|---|---|
| `options.clusterName` | `prod0X` | Record set identifier and DynamoDB row key. |
| `options.bindingDomain` | `fake.me.io` | Only hosts ending with this get records. |
| `options.backendType` | `fake` | `fake` or `dynamoDB`. |
| `options.initialWeight` | `100` | Cluster weight, or the first value of the row. |
| `options.tableName`, `options.awsRegion` | `k8s-traffic-controller`, `eu-fake-1` | DynamoDB table and region. |
| `options.awsHealthCheckID` | a placeholder | Route 53 health check attached to the Ingress records. |
| `options.annotationFilter` | empty | As `key=value`, only handle Ingresses with that annotation. |
| `options.annotationPrefix` | `dns.runetes.dev` | Prefix of `traffic-weight`. |
| `iam.role` | empty | Adds the `iam.amazonaws.com/role` pod annotation. |

The binary's own defaults differ: `--initial-weight 0`, `--table-name traffic-controller`, `--aws-region eu-west-1`. A cluster-scoped `ClusterIngressServiceDNSWeight` adds a second record pointing at another `LoadBalancer` Service, see [the site](https://k8s-traffic-controller.runetes.dev/#configure).

## Check and troubleshoot

```bash
kubectl -n traffic-controller rollout status deployment/traffic-controller-controller-manager
kubectl -n traffic-controller logs deployment/traffic-controller-controller-manager
kubectl get dnsendpoints --all-namespaces -o yaml
```

Port 8080 serves `cluster_traffic_controller_ingress_weight_desired` and `..._current`. They update only when an Ingress is reconciled and do not prove DNS changed, so also alert on `controller_runtime_reconcile_errors_total`.

| You see | Likely cause |
|---|---|
| The pod exits at startup | Unknown backend, unreadable DynamoDB row, or a missing CRD. |
| No `DNSEndpoint` | The annotation filter excludes the Ingress. |
| Empty endpoints or targets | No host ends with the binding domain, or the load balancer has no host name. |
| Weight 0 | A Service in the Ingress has no ready endpoints. |
| An Ingress is not updated | Invalid or negative `traffic-weight`, or an extra-target Service selector matching none or several. |

## Known limitations

- Route 53 and Ingress only: no Gateway API, and load balancers that report only an IP address get no target.
- A `resource` backend in an Ingress rule makes the controller panic.
- In `ClusterIngressServiceDNSWeight`, `ingressSelector.matchLabels` and `matchExpressions` do not restrict anything, and `serviceSelector.matchExpressions` is ignored.
- A matching Service without a load balancer skips the remaining extra targets of that Ingress.
- The binding domain is a plain suffix: `example.com` also matches `badexample.com`.
- It overwrites a `DNSEndpoint` that has the same name as a handled Ingress.
- A DynamoDB write error other than a cancelled transaction stops the process.
- `make manager` and `make run` point at a `main.go` that does not exist.

## Documentation

<https://k8s-traffic-controller.runetes.dev/>, built from [`site/`](site/), has every flag and the metrics.

## Develop

```bash
go test ./...
```

Set `RUN_INTEGRATION_TESTS=true` to include the integration tests, as CI does. See [CONTRIBUTING.md](CONTRIBUTING.md) and [CODE-CONTRIBUTIONS.md](CODE-CONTRIBUTIONS.md).

## Licence

[MIT](LICENSE), copyright Adevinta. See also [DISCLAIMER.md](DISCLAIMER.md).
