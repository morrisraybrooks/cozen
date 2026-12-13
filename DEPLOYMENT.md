# Cozen Deployment Guide

## Overview

This guide covers deploying Cozen Harness in various environments:

1. **Local Development** - Single machine development
2. **Docker** - Containerized deployment
3. **Docker Compose** - Multi-container deployment
4. **Kubernetes** - Production cluster deployment

## Prerequisites

### Common Requirements

- Go 1.20+ (for local development)
- Git
- Make (optional, but recommended)

### Docker Requirements

- Docker Engine 20.10+
- Docker Compose 2.0+

### Kubernetes Requirements

- Kubernetes 1.20+
- kubectl
- Helm (optional)

---

## 1. Local Development

### Quick Start

```bash
# Clone the repository
git clone https://github.com/morrisraybrooks/cozen.git
cd cozen

# Build and run
go run ./cmd/cozen

# Access the application
# Open http://localhost:8080 in your browser
```

### Configuration

```bash
# Copy and edit the configuration
cp config.yaml config.local.yaml

# Edit config.local.yaml
nano config.local.yaml

# Run with custom configuration
go run ./cmd/cozen --config config.local.yaml
```

### Environment Variables

```bash
# Set environment variables
export DATABASE_HOST=localhost
export DATABASE_PORT=5432
export DATABASE_USER=cozen
export DATABASE_PASSWORD=cozen
export DATABASE_NAME=cozen
export SERVER_PORT=8080
export JWT_SECRET=my-secret-key

# Run
go run ./cmd/cozen
```

### Using Make

```bash
# Build
make build

# Run
make run

# Run in development mode
make run-dev

# Run tests
make test

# Clean
make clean
```

---

## 2. Docker

### Build the Image

```bash
# Build the Docker image
docker build -t cozen-harness:latest .

# Build with version tag
docker build -t cozen-harness:v0.1.0 .
```

### Run the Container

```bash
# Create certificates directory
mkdir -p certs

# Run with default configuration
docker run -d \
  --name cozen \
  -p 8080:8080 \
  -p 8081:8081 \
  -v $(pwd)/certs:/app/certs:ro \
  -v $(pwd)/plugins:/app/plugins:ro \
  cozen-harness:latest

# Run with environment variables
docker run -d \
  --name cozen \
  -p 8080:8080 \
  -p 8081:8081 \
  -e DATABASE_HOST=postgres \
  -e DATABASE_PORT=5432 \
  -e DATABASE_USER=cozen \
  -e DATABASE_PASSWORD=cozen \
  -e DATABASE_NAME=cozen \
  -e JWT_SECRET=my-secret-key \
  -v $(pwd)/certs:/app/certs:ro \
  cozen-harness:latest
```

### Docker Commands

```bash
# View logs
docker logs cozen

# View logs in real-time
docker logs -f cozen

# Stop the container
docker stop cozen

# Start the container
docker start cozen

# Restart the container
docker restart cozen

# Remove the container
docker rm cozen

# Remove the image
docker rmi cozen-harness:latest

# View running containers
docker ps

# View all containers (including stopped)
docker ps -a

# Exec into the container
docker exec -it cozen /bin/sh
```

---

## 3. Docker Compose

### Development Setup

```bash
# Start all services (Cozen + PostgreSQL)
docker-compose -f docker-compose.yml -f docker-compose.dev.yml up

# Start in detached mode
docker-compose -f docker-compose.yml -f docker-compose.dev.yml up -d

# View logs
docker-compose logs -f

# View Cozen logs only
docker-compose logs -f cozen

# Stop all services
docker-compose down

# Stop and remove volumes
docker-compose down -v
```

### Production Setup

```bash
# Set environment variables
export POSTGRES_USER=cozen
export POSTGRES_PASSWORD=cozen
export JWT_SECRET=my-production-secret

# Start all services
docker-compose -f docker-compose.yml -f docker-compose.prod.yml up -d

# View logs
docker-compose logs -f cozen

# Stop all services
docker-compose down
```

### Docker Compose Commands

```bash
# View service status
docker-compose ps

# View service logs
docker-compose logs <service>

# Exec into a service
docker-compose exec cozen /bin/sh

# Build and start
docker-compose up --build

# Force recreation of containers
docker-compose up --force-recreate

# Pull latest images
docker-compose pull

# Update images
docker-compose up -d --no-deps
```

---

## 4. Kubernetes

### Prerequisites

1. **Kubernetes Cluster**
   - Minikube (local development)
   - EKS (AWS)
   - GKE (Google Cloud)
   - AKS (Azure)
   - Any Kubernetes 1.20+ cluster

2. **kubectl**
   ```bash
   # Install kubectl
   # See: https://kubernetes.io/docs/tasks/tools/
   
   # Verify installation
   kubectl version --client
   ```

3. **Helm** (optional)
   ```bash
   # Install Helm
   # See: https://helm.sh/docs/intro/install/
   
   # Verify installation
   helm version
   ```

### Using kubectl

#### 1. Create Namespace

```bash
kubectl apply -f k8s/namespace.yaml
```

#### 2. Create Configuration

```bash
kubectl apply -f k8s/configmap.yaml
```

#### 3. Create Secrets

```bash
# Edit secret.yaml with your passwords
nano k8s/secret.yaml

# Apply secrets
kubectl apply -f k8s/secret.yaml
```

#### 4. Create Persistent Volumes

```bash
kubectl apply -f k8s/postgres-pvc.yaml
```

#### 5. Deploy PostgreSQL

```bash
kubectl apply -f k8s/postgres-deployment.yaml

# Wait for PostgreSQL to be ready
kubectl wait --for=condition=ready pod -n cozen -l component=postgres --timeout=300s
```

#### 6. Deploy Cozen

```bash
kubectl apply -f k8s/cozen-deployment.yaml

# Wait for Cozen to be ready
kubectl wait --for=condition=ready pod -n cozen -l component=cozen --timeout=300s
```

#### 7. Deploy Ingress

```bash
kubectl apply -f k8s/ingress.yaml
```

#### 8. Access Cozen

```bash
# Port-forward for development
kubectl port-forward -n cozen svc/cozen 8080:8080

# Access via ingress (production)
# Configure DNS to point to your ingress controller
# Then access: https://cozen.example.com
```

### Using Helm

#### 1. Install Chart

```bash
# Add Helm repository (if applicable)
# helm repo add cozen https://charts.cozen.example.com

# Install with default values
helm upgrade --install cozen ./k8s/helm/cozen -n cozen --create-namespace
```

#### 2. Customize Values

```bash
# Create custom values file
cp k8s/helm/cozen/values.yaml values-custom.yaml
nano values-custom.yaml

# Install with custom values
helm upgrade --install cozen ./k8s/helm/cozen -n cozen --values values-custom.yaml --create-namespace
```

#### 3. Upgrade

```bash
# Update the chart
helm upgrade cozen ./k8s/helm/cozen -n cozen --values values-custom.yaml
```

#### 4. Uninstall

```bash
helm uninstall cozen -n cozen
```

### Kubernetes Commands

```bash
# View pods
kubectl get pods -n cozen

# View pod details
kubectl describe pod -n cozen <pod-name>

# View pod logs
kubectl logs -n cozen <pod-name>

# View pod logs in real-time
kubectl logs -f -n cozen <pod-name>

# Exec into a pod
kubectl exec -it -n cozen <pod-name> -- /bin/sh

# View services
kubectl get svc -n cozen

# View deployments
kubectl get deployments -n cozen

# View ingress
kubectl get ingress -n cozen

# View persistent volumes
kubectl get pvc -n cozen

# View configmaps
kubectl get configmap -n cozen

# View secrets
kubectl get secrets -n cozen

# Scale deployment
kubectl scale -n cozen deployment/cozen --replicas=3

# Rollout status
kubectl rollout status -n cozen deployment/cozen

# Rollout history
kubectl rollout history -n cozen deployment/cozen

# Rollback
kubectl rollout undo -n cozen deployment/cozen

# Delete pod (for debugging)
kubectl delete pod -n cozen <pod-name>
```

---

## 5. Minikube (Local Kubernetes)

### Setup

```bash
# Install Minikube
# See: https://minikube.sigs.k8s.io/docs/start/

# Start Minikube
minikube start --driver=docker --cpus=4 --memory=8g

# Verify
minikube status
kubectl get nodes
```

### Deploy Cozen

```bash
# Create namespace
kubectl create namespace cozen

# Deploy PostgreSQL
kubectl apply -n cozen -f k8s/postgres-pvc.yaml
kubectl apply -n cozen -f k8s/postgres-deployment.yaml

# Wait for PostgreSQL
kubectl wait --for=condition=ready pod -n cozen -l component=postgres --timeout=300s

# Deploy Cozen
kubectl apply -n cozen -f k8s/configmap.yaml
kubectl apply -n cozen -f k8s/secret.yaml
kubectl apply -n cozen -f k8s/cozen-deployment.yaml

# Wait for Cozen
kubectl wait --for=condition=ready pod -n cozen -l component=cozen --timeout=300s

# Access Cozen
kubectl port-forward -n cozen svc/cozen 8080:8080
```

### Minikube Commands

```bash
# Open Minikube dashboard
minikube dashboard

# View Minikube IP
minikube ip

# View Minikube services
minikube service list -n cozen

# Open service in browser
minikube service -n cozen cozen

# SSH into Minikube
minikube ssh

# Stop Minikube
minikube stop

# Delete Minikube
minikube delete
```

---

## Configuration Reference

### Environment Variables

| Variable | Default | Description |
|----------|---------|-------------|
| DATABASE_HOST | postgres | Database host |
| DATABASE_PORT | 5432 | Database port |
| DATABASE_NAME | cozen | Database name |
| DATABASE_USER | cozen | Database user |
| DATABASE_PASSWORD | cozen | Database password |
| SERVER_HOST | 0.0.0.0 | Server host |
| SERVER_PORT | 8080 | Server port |
| PROXY_PORT | 8081 | Proxy port |
| JWT_SECRET | cozen-default-secret-change-me | JWT signing secret |
| JWT_EXPIRATION | 24h | JWT expiration time |
| REFRESH_EXPIRATION | 168h | Refresh token expiration |
| LOG_LEVEL | info | Logging level |
| LOG_FORMAT | text | Logging format |
| PLUGIN_DIR | plugins | Plugin directory |
| ENVIRONMENT | development | Environment mode |

### Configuration File

Example `config.yaml`:

```yaml
server:
  host: 0.0.0.0
  port: 8080

database:
  host: postgres
  port: 5432
  database: cozen
  user: cozen
  password: cozen
  sslmode: disable

proxy:
  host: 0.0.0.0
  port: 8081
  enable_https: false
  cert_path: certs/proxy.crt
  key_path: certs/proxy.key

agents:
  worker_count: 3
  max_intents_per_cycle: 4
  cycle_interval_seconds: 10

logging:
  level: info
  format: text
  output: stdout

auth:
  jwt_secret: my-secret-key
  token_expiration: 24h
  refresh_expiration: 168h
  enable_api_keys: true
  enable_jwt: true
```

---

## Troubleshooting

### Common Issues

#### 1. Database Connection Failed

**Symptom**: Cozen fails to start with database connection error

**Solution**:
```bash
# Check database is running
docker ps | grep postgres

# Check database logs
docker logs <postgres-container>

# Verify connection details
echo "Host: $DATABASE_HOST"
echo "Port: $DATABASE_PORT"
echo "User: $DATABASE_USER"

# Test connection manually
psql -h $DATABASE_HOST -p $DATABASE_PORT -U $DATABASE_USER -d $DATABASE_NAME
```

#### 2. Port Already in Use

**Symptom**: Error: address already in use

**Solution**:
```bash
# Find which process is using the port
lsof -i :8080

# Kill the process
kill -9 <PID>

# Or use a different port
export SERVER_PORT=8081
```

#### 3. Permission Denied

**Symptom**: Permission denied when accessing files

**Solution**:
```bash
# Make sure directories are writable
chmod -R 755 certs
chmod -R 755 plugins
chmod -R 755 data

# Or run as root (not recommended)
sudo docker run ...
```

#### 4. JWT Secret Not Set

**Symptom**: Authentication fails with invalid token

**Solution**:
```bash
# Set JWT secret
export JWT_SECRET=my-strong-secret-key

# Or update in secret.yaml
nano k8s/secret.yaml
```

#### 5. Out of Memory

**Symptom**: Container crashes with OOM error

**Solution**:
```bash
# Increase memory limits
docker run --memory=2g ...

# Or in Kubernetes
kubectl patch deployment cozen -p '{"spec":{"template":{"spec":{"containers":[{"name":"cozen","resources":{"limits":{"memory":"2Gi"}}}]}}}}'
```

### Debugging Tips

```bash
# View logs
docker logs <container>
kubectl logs <pod>

# Exec into container
docker exec -it <container> /bin/sh
kubectl exec -it <pod> -- /bin/sh

# Check environment variables
docker exec <container> env
kubectl exec <pod> -- env

# Check configuration
docker exec <container> cat /app/config.yaml
kubectl exec <pod> -- cat /app/config.yaml

# Test API endpoints
curl -v http://localhost:8080/api/health
curl -v http://localhost:8080/api/agents

# Check network connectivity
docker exec <container> ping postgres
kubectl exec <pod> -- ping cozen-postgres

# Check database connectivity
docker exec <container> nc -zv postgres 5432
kubectl exec <pod> -- nc -zv cozen-postgres 5432
```

---

## Performance Tuning

### Resource Limits

**Docker**:
```bash
docker run --memory=2g --cpus=2 ...
```

**Kubernetes**:
```yaml
resources:
  requests:
    cpu: 1
    memory: 1Gi
  limits:
    cpu: 2
    memory: 2Gi
```

### Database Optimization

**PostgreSQL Configuration**:
```yaml
# In docker-compose.yml or postgres-deployment.yaml
environment:
  POSTGRES_CONFIG_FILE: /etc/postgresql/postgresql.conf
volumes:
  - ./postgresql.conf:/etc/postgresql/postgresql.conf:ro
```

**Example postgresql.conf**:
```conf
max_connections = 200
shared_buffers = 1GB
effective_cache_size = 3GB
work_mem = 16MB
maintenance_work_mem = 512MB
random_page_cost = 1.1
effective_io_concurrency = 200
```

### Cozen Optimization

**Configuration**:
```yaml
agents:
  worker_count: 5
  max_intents_per_cycle: 10
  cycle_interval_seconds: 5
```

**Environment**:
```bash
export GOMAXPROCS=4
export GOMEMLIMIT=2GiB
```

---

## Security Best Practices

### 1. Secrets Management

- **Never hardcode secrets** in configuration files
- **Use environment variables** or secrets
- **Rotate secrets** regularly

**Kubernetes**:
```bash
# Create secret from literal
kubectl create secret generic cozen-secrets -n cozen \
  --from-literal=JWT_SECRET=my-secret \
  --from-literal=POSTGRES_PASSWORD=my-password

# Create secret from file
kubectl create secret generic cozen-secrets -n cozen \
  --from-file=JWT_SECRET=jwt-secret.txt \
  --from-file=POSTGRES_PASSWORD=postgres-password.txt
```

### 2. Network Security

- **Use network policies** to restrict pod communication
- **Enable TLS** for all external traffic
- **Use ingress controllers** with SSL termination

**Network Policy Example**:
```yaml
apiVersion: networking.k8s.io/v1
kind: NetworkPolicy
metadata:
  name: cozen-network-policy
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

### 3. Pod Security

- **Run as non-root** user
- **Drop all capabilities**
- **Use read-only root filesystem** where possible

**Security Context Example**:
```yaml
securityContext:
  runAsNonRoot: true
  runAsUser: 1001
  allowPrivilegeEscalation: false
  readOnlyRootFilesystem: true
  capabilities:
    drop:
      - ALL
```

### 4. TLS/SSL

**Self-signed Certificate**:
```bash
# Generate self-signed certificate
openssl req -x509 -nodes -days 365 -newkey rsa:2048 \
  -keyout certs/tls.key -out certs/tls.crt \
  -subj "/CN=cozen.example.com/O=Cozen/C=US"

# Create Kubernetes secret
kubectl create secret tls cozen-tls -n cozen \
  --cert=certs/tls.crt --key=certs/tls.key
```

**Let's Encrypt Certificate**:
```bash
# Install cert-manager
kubectl apply -f https://github.com/cert-manager/cert-manager/releases/download/v1.11.0/cert-manager.yaml

# Create ClusterIssuer
cat <<EOF | kubectl apply -f -
apiVersion: cert-manager.io/v1
kind: ClusterIssuer
metadata:
  name: letsencrypt-prod
spec:
  acme:
    server: https://acme-v02.api.letsencrypt.org/directory
    email: admin@cozen.example.com
    privateKeySecretRef:
      name: letsencrypt-prod
    solvers:
    - http01:
        ingress:
          class: nginx
EOF

# Create Certificate
cat <<EOF | kubectl apply -f -
apiVersion: cert-manager.io/v1
kind: Certificate
metadata:
  name: cozen-tls
  namespace: cozen
spec:
  secretName: cozen-tls
  issuerRef:
    name: letsencrypt-prod
    kind: ClusterIssuer
  dnsNames:
  - cozen.example.com
EOF
```

---

## Backup and Restore

### Database Backup

**PostgreSQL**:
```bash
# Backup
pg_dump -h localhost -p 5432 -U cozen -d cozen > cozen-backup.sql

# Restore
psql -h localhost -p 5432 -U cozen -d cozen < cozen-backup.sql
```

**Docker**:
```bash
# Backup
docker exec cozen-postgres pg_dump -U cozen -d cozen > cozen-backup.sql

# Restore
cat cozen-backup.sql | docker exec -i cozen-postgres psql -U cozen -d cozen
```

**Kubernetes**:
```bash
# Backup
kubectl exec -n cozen deployment/cozen-postgres -- pg_dump -U cozen -d cozen > cozen-backup.sql

# Restore
cat cozen-backup.sql | kubectl exec -i -n cozen deployment/cozen-postgres -- psql -U cozen -d cozen
```

### Volume Backup

**Docker**:
```bash
# List volumes
docker volume ls

# Backup volume
docker run --rm -v cozen-postgres-data:/volume -v $(pwd):/backup alpine tar cvf /backup/cozen-postgres-data.tar /volume

# Restore volume
docker run --rm -v cozen-postgres-data:/volume -v $(pwd):/backup alpine tar xvf /backup/cozen-postgres-data.tar -C /
```

**Kubernetes**:
```bash
# List PVCs
kubectl get pvc -n cozen

# Backup PVC
kubectl exec -n cozen deployment/cozen-postgres -- tar cvf /tmp/backup.tar /var/lib/postgresql/data
kubectl cp -n cozen cozen-postgres-<pod>:/tmp/backup.tar ./cozen-postgres-data.tar

# Restore PVC
kubectl cp -n cozen ./cozen-postgres-data.tar cozen-postgres-<pod>:/tmp/backup.tar
kubectl exec -n cozen deployment/cozen-postgres -- tar xvf /tmp/backup.tar -C /
```

---

## Monitoring and Logging

### Logging

**View Logs**:
```bash
# Docker
docker logs -f cozen

# Docker Compose
docker-compose logs -f cozen

# Kubernetes
kubectl logs -f -n cozen deployment/cozen
```

**Log Aggregation**:
```bash
# EFK Stack (Elasticsearch, Fluentd, Kibana)
# Prometheus + Grafana + Loki
# See: https://grafana.com/oss/loki/
```

### Monitoring

**Prometheus**:
```yaml
# Add to cozen-deployment.yaml
annotations:
  prometheus.io/scrape: "true"
  prometheus.io/port: "8080"
  prometheus.io/path: "/metrics"
```

**Grafana Dashboard**:
```bash
# Install Grafana
helm repo add grafana https://grafana.github.io/helm-charts
helm upgrade --install grafana grafana/grafana -n monitoring

# Access Grafana
kubectl port-forward -n monitoring svc/grafana 3000:3000
```

### Health Checks

**Manual Health Check**:
```bash
# Check API health
curl -v http://localhost:8080/api/health

# Check WebSocket health
curl -v http://localhost:8080/api/ws/health
```

**Kubernetes Health Check**:
```bash
# Check pod status
kubectl get pods -n cozen

# Check liveness probe
kubectl describe pod -n cozen <pod-name>
```

---

## Upgrading

### Version Compatibility

| Cozen Version | Kubernetes Version | Docker Version |
|---------------|-------------------|---------------|
| 0.1.0+ | 1.20+ | 20.10+ |

### Upgrade Steps

**Docker**:
```bash
# Pull latest image
docker pull cozen-harness:latest

# Stop old container
docker stop cozen

# Remove old container
docker rm cozen

# Run new container
docker run -d --name cozen cozen-harness:latest
```

**Kubernetes**:
```bash
# Update image
kubectl set image -n cozen deployment/cozen cozen=cozen-harness:latest

# Check rollout status
kubectl rollout status -n cozen deployment/cozen

# Roll back if needed
kubectl rollout undo -n cozen deployment/cozen
```

### Database Migrations

```bash
# Exec into Cozen pod
kubectl exec -it -n cozen deployment/cozen -- /bin/sh

# Run migrations
./cozen --migrate

# Exit
exit
```

---

## Uninstalling

### Docker

```bash
# Stop containers
docker-compose down

# Remove images
docker rmi cozen-harness:latest

# Remove volumes
docker volume prune
```

### Kubernetes

```bash
# Delete namespace
kubectl delete namespace cozen

# Or delete specific resources
kubectl delete -f k8s/ --recursive

# Remove Helm chart
helm uninstall cozen -n cozen
```

---

## Support

For issues or questions:

1. **Check the logs** for error messages
2. **Verify configuration** in config.yaml
3. **Review environment variables**
4. **Check network connectivity**
5. **Consult the documentation**
6. **Open an issue** on GitHub

---

## Quick Reference Commands

| Action | Docker | Docker Compose | Kubernetes |
|--------|--------|----------------|-------------|
| Build | `docker build -t cozen .` | `docker-compose build` | `kubectl apply -f k8s/` |
| Start | `docker run -d cozen` | `docker-compose up -d` | `kubectl apply -f k8s/` |
| Stop | `docker stop cozen` | `docker-compose down` | `kubectl delete -f k8s/` |
| Logs | `docker logs -f cozen` | `docker-compose logs -f` | `kubectl logs -f deployment/cozen` |
| Exec | `docker exec -it cozen sh` | `docker-compose exec cozen sh` | `kubectl exec -it deployment/cozen -- sh` |
| Status | `docker ps` | `docker-compose ps` | `kubectl get pods` |
| Update | `docker pull cozen` | `docker-compose pull` | `kubectl set image deployment/cozen cozen=cozen:latest` |

---

## Conclusion

This guide provides comprehensive instructions for deploying Cozen Harness in various environments. Choose the deployment method that best fits your use case:

- **Local Development**: For development and testing
- **Docker**: For single-container deployment
- **Docker Compose**: For multi-container local development
- **Kubernetes**: For production cluster deployment

For production deployments, we recommend using Kubernetes with proper security configurations, monitoring, and logging.
