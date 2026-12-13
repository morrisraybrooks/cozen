# Cozen Kubernetes Deployment

## Overview

This directory contains Kubernetes manifests for deploying Cozen Harness on Kubernetes. The deployment includes:

- Cozen application
- PostgreSQL database
- Persistent volumes
- Services
- Ingress

## Prerequisites

- Kubernetes cluster (v1.20+)
- kubectl (v1.20+)
- Helm (optional, for Helm-based deployment)
- Storage class configured (for persistent volumes)

## Quick Start

### 1. Create Namespace

```bash
kubectl apply -f namespace.yaml
```

### 2. Create Configuration

```bash
kubectl apply -f configmap.yaml
```

### 3. Create Secrets

Edit `secret.yaml` to set your passwords and JWT secret:

```yaml
stringData:
  JWT_SECRET: "your-strong-secret-key-here"
  POSTGRES_PASSWORD: "your-postgres-password"
```

Then apply:

```bash
kubectl apply -f secret.yaml
```

### 4. Create Persistent Volumes

```bash
kubectl apply -f postgres-pvc.yaml
```

### 5. Deploy PostgreSQL

```bash
kubectl apply -f postgres-deployment.yaml
```

Wait for PostgreSQL to be ready:

```bash
kubectl wait --for=condition=ready pod -n cozen -l component=postgres --timeout=300s
```

### 6. Deploy Cozen

```bash
kubectl apply -f cozen-deployment.yaml
```

Wait for Cozen to be ready:

```bash
kubectl wait --for=condition=ready pod -n cozen -l component=cozen --timeout=300s
```

### 7. Access Cozen

#### Port-forward (for development):

```bash
kubectl port-forward -n cozen svc/cozen 8080:8080
```

Then access: http://localhost:8080

#### External Access (for production):

Deploy the ingress:

```bash
kubectl apply -f ingress.yaml
```

Then access via your configured host (e.g., https://cozen.example.com)

## Configuration

### Environment Variables

The Cozen deployment uses the following environment variables:

| Variable | Default | Description |
|----------|---------|-------------|
| DATABASE_HOST | cozen-postgres | PostgreSQL host |
| DATABASE_PORT | 5432 | PostgreSQL port |
| DATABASE_NAME | cozen | Database name |
| DATABASE_USER | cozen | Database user |
| DATABASE_PASSWORD | cozen | Database password |
| JWT_SECRET | (from secret) | JWT signing secret |
| SERVER_HOST | 0.0.0.0 | Server host |
| SERVER_PORT | 8080 | Server port |
| PROXY_PORT | 8081 | Proxy port |
| LOG_LEVEL | info | Logging level |
| LOG_FORMAT | json | Logging format |
| PLUGIN_DIR | /app/plugins | Plugin directory |

### Custom Configuration

To customize the configuration, edit the `configmap.yaml` file:

```yaml
data:
  config.yaml: |
    server:
      host: 0.0.0.0
      port: 8080
    database:
      host: cozen-postgres
      port: 5432
      database: cozen
      ...
```

## Persistent Storage

The deployment uses persistent volumes for:

1. **PostgreSQL data** - 10Gi by default
2. **Cozen data** - 5Gi by default (for plugins, captures, etc.)

To change the size, edit the PVC files:

```yaml
resources:
  requests:
    storage: 20Gi
```

## Scaling

### Horizontal Pod Autoscaling

To enable horizontal pod autoscaling:

```bash
kubectl autoscale -n cozen deployment/cozen --cpu-percent=80 --min=1 --max=3
```

### Resource Limits

To adjust resource limits, edit the `cozen-deployment.yaml`:

```yaml
resources:
  requests:
    cpu: 500m
    memory: 512Mi
  limits:
    cpu: 2
    memory: 2Gi
```

## Monitoring

### Liveness and Readiness Probes

The deployment includes liveness and readiness probes:

```yaml
livenessProbe:
  httpGet:
    path: /api/health
    port: 8080
  initialDelaySeconds: 30
  periodSeconds: 10

readinessProbe:
  httpGet:
    path: /api/health
    port: 8080
  initialDelaySeconds: 5
  periodSeconds: 5
```

### Prometheus Monitoring

To enable Prometheus monitoring, add the following annotations to the deployment:

```yaml
annotations:
  prometheus.io/scrape: "true"
  prometheus.io/port: "8080"
  prometheus.io/path: "/metrics"
```

## Security

### Security Context

The deployment runs as non-root user with restricted permissions:

```yaml
securityContext:
  runAsNonRoot: true
  runAsUser: 1001
  allowPrivilegeEscalation: false
  readOnlyRootFilesystem: false
  capabilities:
    drop:
      - ALL
```

### TLS/SSL

To enable TLS, configure the ingress with your TLS certificate:

```yaml
tls:
  - hosts:
    - cozen.example.com
    secretName: cozen-tls
```

Then create the TLS secret:

```bash
kubectl create secret tls cozen-tls --cert=cert.pem --key=key.pem -n cozen
```

### Network Policies

To restrict network access, create a network policy:

```yaml
apiVersion: networking.k8s.io/v1
kind: NetworkPolicy
metadata:
  name: cozen-network-policy
  namespace: cozen
spec:
  podSelector:
    matchLabels:
      app: cozen-harness
  policyTypes:
  - Ingress
  - Egress
  ingress:
  - from:
    - podSelector:
        matchLabels:
          app: cozen-harness
  egress:
  - to:
    - podSelector:
        matchLabels:
          component: postgres
    ports:
    - protocol: TCP
      port: 5432
```

## Upgrading

### Rolling Update

To perform a rolling update:

```bash
# Update the image in the deployment
kubectl set image -n cozen deployment/cozen cozen=cozen-harness:v2.0.0

# Watch the rollout
kubectl rollout status -n cozen deployment/cozen

# Roll back if needed
kubectl rollout undo -n cozen deployment/cozen
```

### Database Migrations

If you need to run database migrations:

```bash
# Exec into the Cozen pod
kubectl exec -it -n cozen deployment/cozen -- /bin/sh

# Run migrations manually
# ./cozen --migrate
```

## Backup and Restore

### Backup PostgreSQL

```bash
kubectl exec -n cozen deployment/cozen-postgres -- pg_dump -U cozen -d cozen > cozen-backup.sql
```

### Restore PostgreSQL

```bash
kubectl exec -i -n cozen deployment/cozen-postgres -- psql -U cozen -d cozen < cozen-backup.sql
```

## Troubleshooting

### Check Pod Status

```bash
kubectl get pods -n cozen
```

### Check Pod Logs

```bash
kubectl logs -n cozen deployment/cozen
```

### Check Events

```bash
kubectl get events -n cozen --sort-by='.metadata.creationTimestamp'
```

### Check Service

```bash
kubectl get svc -n cozen
```

### Check Ingress

```bash
kubectl get ingress -n cozen
```

### Port-forward for Debugging

```bash
kubectl port-forward -n cozen svc/cozen 8080:8080
```

### Exec into Pod

```bash
kubectl exec -it -n cozen deployment/cozen -- /bin/sh
```

## Cleanup

To remove all Cozen resources:

```bash
kubectl delete -f . --recursive -n cozen
```

## Helm Deployment (Optional)

If you prefer using Helm, see the `helm/cozen` directory:

```bash
# Install
helm upgrade --install cozen ./helm/cozen -n cozen --create-namespace

# Uninstall
helm uninstall cozen -n cozen

# Upgrade
helm upgrade cozen ./helm/cozen -n cozen
```

## Customization

All manifests can be customized to fit your specific requirements:

- Change resource limits in `cozen-deployment.yaml`
- Change PostgreSQL configuration in `postgres-deployment.yaml`
- Change storage sizes in PVC files
- Change environment variables in deployment files
- Add custom labels and annotations

## Support

For issues or questions, please refer to the main Cozen documentation or open an issue on GitHub.
