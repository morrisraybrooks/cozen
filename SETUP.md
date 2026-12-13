# Cozen Setup Guide

This guide walks you through setting up Cozen for development and production use.

## Table of Contents
- [Prerequisites](#prerequisites)
- [Quick Start](#quick-start)
- [Manual Setup](#manual-setup)
- [Configuration](#configuration)
- [Database Setup](#database-setup)
- [Development Workflow](#development-workflow)
- [Production Deployment](#production-deployment)
- [Troubleshooting](#troubleshooting)

## Prerequisites

### Required Software

| Software | Version | Purpose |
|----------|---------|---------|
| Go | 1.21+ | Backend development |
| PostgreSQL | 14+ | Knowledge graph storage |
| Git | Latest | Version control |
| Make | Latest | Build automation |
| Docker | 20.10+ | Containerized deployment (optional) |
| Node.js | 18+ | Next.js console development (optional) |

### Go Dependencies

Install Go 1.21 or later:
```bash
# On Ubuntu/Debian
sudo apt update
sudo apt install golang-go

# On macOS (using Homebrew)
brew install go

# Verify installation
go version
```

### PostgreSQL Setup

#### Option 1: Docker (Recommended for Development)
```bash
# Start PostgreSQL container
docker run --name cozen-postgres -e POSTGRES_USER=cozen -e POSTGRES_PASSWORD=cozen -e POSTGRES_DB=cozen -p 5432:5432 -d postgres:15-alpine
```

#### Option 2: Local Installation

**Ubuntu/Debian:**
```bash
sudo apt update
sudo apt install postgresql postgresql-contrib

# Create user and database
sudo -u postgres createuser cozen
sudo -u postgres createdb -O cozen cozen
sudo -u postgres psql -c "ALTER USER cozen WITH PASSWORD 'cozen';"
```

**macOS (Homebrew):**
```bash
brew install postgresql
brew services start postgresql

# Create user and database
createuser cozen
createdb -O cozen cozen
psql -c "ALTER USER cozen WITH PASSWORD 'cozen';"
```

**Windows:**
Download and install PostgreSQL from https://www.postgresql.org/download/windows/

## Quick Start

The fastest way to get Cozen running:

```bash
# Clone the repository
git clone https://github.com/morrisraybrooks/cozen
cd cozen

# Start PostgreSQL with Docker
docker-compose up -d postgres

# Wait for PostgreSQL to be ready
sleep 5

# Run database migrations
make migrate

# Build and run Cozen
make dev
```

Visit http://localhost:8080 to access the web console.

## Manual Setup

### 1. Clone the Repository

```bash
git clone https://github.com/morrisraybrooks/cozen
cd cozen
```

### 2. Install Go Dependencies

```bash
# Download dependencies
go mod download

# Verify no errors
go mod tidy
```

### 3. Configure Database

Edit `config.yaml`:
```yaml
database:
  host: localhost  # or your PostgreSQL host
  port: 5432
  database: cozen
  user: cozen
  password: cozen
  sslmode: disable  # Use 'require' for production
```

### 4. Run Migrations

```bash
# Build and run migrations
make migrate
```

Or manually:
```bash
go build -o bin/cozen ./cmd/cozen
./bin/cozen -config config.yaml -migrate
```

### 5. Start Cozen

```bash
# Development mode (auto-rebuilds)
make dev

# Or production mode
go build -o bin/cozen ./cmd/cozen
./bin/cozen -config config.yaml
```

## Configuration

### Main Configuration File

The primary configuration file is `config.yaml`. Here's a complete example:

```yaml
# Server configuration
server:
  host: 0.0.0.0  # Bind to all interfaces for Docker
  port: 8080

# Database configuration
database:
  host: localhost
  port: 5432
  database: cozen
  user: cozen
  password: cozen
  sslmode: disable  # Options: disable, allow, prefer, require

# MITM Proxy configuration
proxy:
  host: 0.0.0.0
  port: 8081
  cert_path: certs/proxy.crt
  key_path: certs/proxy.key
  enable_https: true

# Agent configuration
agents:
  worker_count: 3          # Number of parallel worker agents
  max_intents_per_cycle: 4  # Max intents per planning cycle
  cycle_interval_seconds: 10 # Time between planning cycles
  
  # Tool execution timeouts (seconds)
  tool_timeouts:
    default: 30
    nmap: 120
    metasploit: 300
    burpsuite: 600
  
  # LLM API endpoints
  llm_endpoints:
    openai: https://api.openai.com/v1
    anthropic: https://api.anthropic.com/v1
    deepseek: https://api.deepseek.com/v1
  
  # LLM API keys (empty by default, set via environment)
  llm_api_keys:
    openai: ""
    anthropic: ""
    deepseek: ""
```

### Environment Variables

For security, use environment variables for sensitive data:

```bash
# PostgreSQL
export DATABASE_HOST=localhost
export DATABASE_PORT=5432
export DATABASE_NAME=cozen
export DATABASE_USER=cozen
export DATABASE_PASSWORD=cozen

# LLM API Keys
export OPENAI_API_KEY=your-key
export ANTHROPIC_API_KEY=your-key
export DEEPSEEK_API_KEY=your-key

# Server
export SERVER_HOST=0.0.0.0
export SERVER_PORT=8080
```

Then reference them in `config.yaml`:
```yaml
llm_api_keys:
  openai: "${OPENAI_API_KEY}"
  anthropic: "${ANTHROPIC_API_KEY}"
```

### Proxy Certificates

For the MITM proxy to work with HTTPS, you need certificates:

```bash
# Create certs directory
mkdir -p certs

# Generate self-signed certificate
openssl req -x509 -newkey rsa:4096 -keyout certs/proxy.key -out certs/proxy.crt -days 365 -nodes -subj "/CN=Cozen Proxy"

# Trust the certificate on your system
# On macOS:
sudo security add-trusted-cert -d -r trustRoot -k /Library/Keychains/System.keychain certs/proxy.crt

# On Linux (Ubuntu/Debian):
sudo cp certs/proxy.crt /usr/local/share/ca-certificates/
sudo update-ca-certificates
```

## Database Setup

### Running Migrations

Migrations are applied automatically on first run, or manually:

```bash
# Manual migration
make migrate

# Or with flags
./bin/cozen -config config.yaml -migrate
```

### Database Schema

The knowledge graph uses the following tables:

- `nodes` - Entities (assets, credentials, vulnerabilities, etc.)
- `edges` - Relationships between entities
- `agent_states` - Current state of each agent
- `goals` - High-level objectives
- `intents` - Prioritized tasks
- `tasks` - Executable tasks for workers
- `findings` - Discovered vulnerabilities
- `proxy_captures` - Captured HTTP/HTTPS traffic
- `schema_migrations` - Track applied migrations

### Resetting the Database

```bash
# Drop and recreate database (WARNING: deletes all data)
dropdb cozen
createdb cozen -O cozen

# Re-run migrations
make migrate
```

## Development Workflow

### Local Development

```bash
# Start PostgreSQL
docker-compose up -d postgres

# In one terminal: Build and run
make dev

# In another terminal: Run tests
make test

# In another terminal: Run migrations
make migrate
```

### Next.js Console Development

When the Next.js console is added:

```bash
# Navigate to console directory
cd internal/web/console

# Install dependencies
npm install

# Run development server
npm run dev

# Build for production
npm run build

# The build output will be embedded in the Go binary
```

### Code Structure

```
cozen/
├── cmd/cozen/main.go          # Application entry point
├── internal/
│   ├── agent/                 # Agent implementations
│   │   ├── core/              # Agent interfaces and orchestrator
│   │   └── {goals,planner,worker,chat,reporter,retester}/
│   ├── api/                   # HTTP API handlers
│   ├── db/                    # Database layer
│   ├── proxy/                 # MITM Proxy
│   └── web/                   # Embedded Next.js console
├── pkg/                       # Shared packages
└── migrations/                # Database migrations
```

### Adding a New Agent

1. Create a new directory in `internal/agent/`:
   ```bash
   mkdir -p internal/agent/newhandler
   ```

2. Create `agent.go`:
   ```go
   package newhandler
   
   import (
       "context"
       "github.com/morrisraybrooks/cozen/internal/agent/core"
   )
   
   type NewHandlerAgent struct {
       *core.BaseAgent
   }
   
   func NewNewHandlerAgent(graphClient core.GraphClient, llmClient core.LLMClient) *NewHandlerAgent {
       agent := &NewHandlerAgent{
           BaseAgent: core.NewBaseAgent(core.AgentType("newhandler"), graphClient, llmClient, nil),
       }
       return agent
   }
   
   func (a *NewHandlerAgent) OnMessage(ctx context.Context, msg core.Message) error {
       // Handle messages
       return nil
   }
   ```

3. Register the agent in `internal/api/router.go`:
   ```go
   // In initializeAgents function
   newHandlerAgent := NewNewHandlerAgent(graphRepo, llmClient)
   orchestrator.Register(newHandlerAgent)
   ```

## Production Deployment

### Docker Deployment

```bash
# Build Docker image
docker-compose build

# Start all services
docker-compose up -d

# View logs
docker-compose logs -f cozen

# Stop services
docker-compose down
```

### Kubernetes Deployment

Create a `k8s/` directory with deployment manifests:

**deployment.yaml:**
```yaml
apiVersion: apps/v1
kind: Deployment
metadata:
  name: cozen
  labels:
    app: cozen
spec:
  replicas: 1
  selector:
    matchLabels:
      app: cozen
  template:
    metadata:
      labels:
        app: cozen
    spec:
      containers:
      - name: cozen
        image: cozen:latest
        ports:
        - containerPort: 8080
        - containerPort: 8081
        env:
        - name: DATABASE_HOST
          value: postgres
        - name: DATABASE_PASSWORD
          valueFrom:
            secretKeyRef:
              name: cozen-secrets
              key: database-password
        volumeMounts:
        - name: certs
          mountPath: /app/certs
          readOnly: true
      volumes:
      - name: certs
        secret:
          secretName: cozen-certs
```

**service.yaml:**
```yaml
apiVersion: v1
kind: Service
metadata:
  name: cozen
spec:
  selector:
    app: cozen
  ports:
  - name: http
    port: 80
    targetPort: 8080
  - name: proxy
    port: 8081
    targetPort: 8081
  type: LoadBalancer
```

**postgres-deployment.yaml:**
```yaml
apiVersion: apps/v1
kind: StatefulSet
metadata:
  name: postgres
spec:
  serviceName: postgres
  replicas: 1
  selector:
    matchLabels:
      app: postgres
  template:
    metadata:
      labels:
        app: postgres
    spec:
      containers:
      - name: postgres
        image: postgres:15-alpine
        ports:
        - containerPort: 5432
        env:
        - name: POSTGRES_USER
          value: cozen
        - name: POSTGRES_PASSWORD
          valueFrom:
            secretKeyRef:
              name: cozen-secrets
              key: database-password
        - name: POSTGRES_DB
          value: cozen
        volumeMounts:
        - name: postgres-data
          mountPath: /var/lib/postgresql/data
  volumeClaimTemplates:
  - metadata:
      name: postgres-data
    spec:
      accessModes: ["ReadWriteOnce"]
      resources:
        requests:
          storage: 10Gi
```

### Systemd Service

Create `/etc/systemd/system/cozen.service`:

```ini
[Unit]
Description=Cozen Harness
After=network.target postgresql.service

[Service]
User=cozen
Group=cozen
WorkingDirectory=/opt/cozen
EnvironmentFile=/etc/cozen/cozen.env
ExecStart=/opt/cozen/bin/cozen -config /opt/cozen/config.yaml
Restart=always
RestartSec=5

[Install]
WantedBy=multi-user.target
```

Then:
```bash
sudo systemctl daemon-reload
sudo systemctl enable cozen
sudo systemctl start cozen
```

## Troubleshooting

### Common Issues

**1. PostgreSQL connection refused**
```bash
# Check if PostgreSQL is running
pg_isready -U cozen -d cozen

# If using Docker, check container status
docker ps

# If PostgreSQL is in a container, check logs
docker logs cozen-postgres
```

**2. Database migrations failing**
```bash
# Check if migrations table exists
psql -U cozen -d cozen -c "SELECT * FROM schema_migrations;"

# Reset and re-run migrations
dropdb cozen
createdb cozen -O cozen
./bin/cozen -config config.yaml -migrate
```

**3. Port already in use**
```bash
# Find and kill the process using the port
sudo lsof -i :8080
kill -9 <PID>

# Or change the port in config.yaml
```

**4. Go module download failures**
```bash
# Clean and re-download modules
go clean -modcache
go mod download
```

**5. Proxy certificate errors**
```bash
# Generate new certificates
rm -rf certs/*
mkdir -p certs
openssl req -x509 -newkey rsa:4096 -keyout certs/proxy.key -out certs/proxy.crt -days 365 -nodes -subj "/CN=Cozen Proxy"

# Trust the certificate on your system
# See the Proxy Certificates section above
```

### Debug Mode

Run with debug logging:
```bash
# Set log level in config.yaml
logging:
  level: debug

# Or set environment variable
LOG_LEVEL=debug ./bin/cozen -config config.yaml
```

### Viewing Logs

```bash
# Docker logs
docker-compose logs -f cozen

# Systemd logs
journalctl -u cozen -f

# Direct output
./bin/cozen -config config.yaml 2>&1 | tee cozen.log
```

## Security Considerations

### Database Security

- Use strong passwords
- Enable SSL for remote connections
- Restrict database access to specific IPs
- Regularly rotate passwords

### API Security

- Use HTTPS for all external connections
- Implement rate limiting
- Use authentication for sensitive endpoints
- Validate all inputs

### Proxy Security

- The MITM proxy can intercept sensitive data
- Only use on authorized engagements
- Ensure certificates are properly secured
- Consider encrypting captured data at rest

### LLM API Keys

- Never commit API keys to version control
- Use environment variables or secrets management
- Rotate keys regularly
- Monitor API usage

## Performance Tuning

### PostgreSQL

```yaml
# In docker-compose.yml for PostgreSQL
environment:
  POSTGRES_USER: cozen
  POSTGRES_PASSWORD: cozen
  POSTGRES_DB: cozen
  # Performance settings
  shared_buffers: 4GB
  effective_cache_size: 12GB
  work_mem: 16MB
  maintenance_work_mem: 512MB
```

### Cozen Configuration

```yaml
agents:
  worker_count: 5          # Increase for more parallel execution
  max_intents_per_cycle: 10 # Increase for larger tasks
  cycle_interval_seconds: 5 # Decrease for faster cycles
  
  tool_timeouts:
    default: 60             # Increase for slow tools
    nmap: 300               # Nmap can take a while
```

## Next Steps

After setting up Cozen, you can:

1. **Start a penetration test**: Use the web console to input your objectives
2. **Monitor progress**: Watch as agents collaborate to achieve your goals
3. **Intervene**: Use the chat interface to guide agents or provide hints
4. **Review findings**: Examine discovered vulnerabilities and assets
5. **Generate reports**: Compile findings into professional reports

## Support

For issues or questions:
- Check the [GitHub Issues](https://github.com/morrisraybrooks/cozen/issues)
- Review this documentation
- Check the logs for error messages

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md) for information on contributing to Cozen.
