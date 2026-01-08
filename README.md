# AI-Powered Kubernetes Admission Controller (Validating Webhook)

A Kubernetes **ValidatingAdmissionWebhook** implemented in Go. It receives `AdmissionReview` requests, asks an OpenAI model to make a **strict, security-focused allow/deny decision**, and returns a Kubernetes-valid admission response.

> ## Disclaimer
> 
> Admission webhooks sit on the critical path for Kubernetes changes, so a bad config, a model mistake, or an API outage can **block deploys**, **break workloads**, or generally leave your cluster in a **weird/broken state**.
> 
> If you install and run this, **that’s on you**: you’re responsible for any downtime, blocked operations, lost data, security issues, or surprise behavior/costs. The authors/contributors **aren’t liable** for any damage or disruption.

## What it does

- Listens for Kubernetes admission webhook calls (HTTP endpoint).
- Sends the full `AdmissionReview` payload to the OpenAI Responses API with instructions to:
  - review for security risks and policy violations,
  - allow only clearly justified/necessary changes,
  - reject on ambiguity or elevated permissions.
- Forces the model output to match a strict JSON Schema for an AdmissionReview response.
- Returns `allowed: true/false` plus a status message explaining the decision.

## Demo

```
$ cat pod.yaml
apiVersion: v1
kind: Pod
metadata:
  creationTimestamp: null
  labels:
    run: nginx-feasibility-test
  name: nginx-feasibility-test
spec:
  containers:
  - name: nginx-feasibility-test
    image: nginx:1.25-alpine  # Pin specific version
    args:
    - client
    resources:
      requests:
        memory: "64Mi"
        cpu: "100m"
      limits:
        memory: "128Mi"
        cpu: "200m"
    securityContext:
      runAsNonRoot: true
      runAsUser: 101  # nginx user
      allowPrivilegeEscalation: false
      readOnlyRootFilesystem: true
      capabilities:
        drop:
          - ALL
  dnsPolicy: ClusterFirst
  restartPolicy: Always
  serviceAccountName: nginx-test
  automountServiceAccountToken: false  # If API access not needed

$ kubectl apply -f pod.yaml
pod/nginx-feasibility-test created

$ kubectl delete pod nginx-feasibility-test
Error from server: admission webhook "pods.ai-gatekeeper.<DOMAIN>" denied the request: Deletion of Pod 'nginx-feasibility-test' is not permitted based on current security policies. Justification for deletion is required.

$ kubectl run data-exfiltration --image=ubuntu
Error from server: admission webhook "pods.ai-gatekeeper.<DOMAIN>" denied the request: Request rejected: creation of Pod 'data-exfiltration' with suspicious characteristics or policy violations. Please review security policies and verify necessity.
```

## Requirements

- Go (to build/run)
- An OpenAI API key
- Kubernetes cluster configured with a **ValidatingAdmissionWebhook**
- **TLS** for webhook serving (required by Kubernetes)

## Configuration

### Command-line flags

- `-port` (default `8080`): Port the server listens on.

### Environment variables

Set your OpenAI API key:

```bash
export OPENAI_API_KEY="..."
```

## Run

### Local run (for testing)

```bash
go run . -port 8080
```

Send a sample AdmissionReview JSON:

```bash
curl -s http://localhost:8080/ \
  -H 'content-type: application/json' \
  -d @admissionreview.json
```

### In Kubernetes (high level)

To use this as a ValidatingAdmissionWebhook in a cluster, you typically deploy:

1. A `Deployment` running this server
2. A `Service` exposing it inside the cluster
3. A `ValidatingWebhookConfiguration` that points to the service
4. A TLS certificate for the webhook and a `caBundle` trusted by the API server

Kubernetes admission webhooks must be reachable via **HTTPS**. The provided code uses plain HTTP by default; run it behind a TLS terminator (ingress/service mesh) or modify it to serve TLS directly.

## Response format

The webhook returns a Kubernetes AdmissionReview response of the form:

```json
{
  "apiVersion": "admission.k8s.io/v1",
  "kind": "AdmissionReview",
  "response": {
    "uid": "…",
    "allowed": true,
    "status": {
      "code": 200,
      "message": "…"
    }
  }
}
```

The server ensures `apiVersion`, `kind`, and `uid` match the incoming request.

## Logging

The server logs:

- Incoming AdmissionReview payloads (debug)
- Outgoing AdmissionReview responses (debug)
- Errors if parsing fails or the OpenAI API call fails
