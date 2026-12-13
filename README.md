# Cozen - Agent Harness for Penetration Testing

**Cozen** is a standalone Go binary with an embedded Next.js web console that coordinates external large language models (LLMs) with standard cybersecurity tools for authorized penetration testing.

## Overview

Cozen is designed as an "agent harness" that:
- Has **no built-in AI model** - connects to external LLMs via APIs (DeepSeek, OpenAI, Anthropic)
- Uses a **multi-agent architecture** where specialized agents collaborate through a shared knowledge graph
- Provides a **web-based console** for operators to input plain-language objectives
- **Captures all traffic** through a built-in MITM proxy for later analysis
- Stores all discovered assets, credentials, and vulnerabilities in a **PostgreSQL-backed knowledge graph**

## Architecture

```
┌─────────────────────────────────────────────────────────────────┐
│                      COZEN HARNESS                              │
│  ┌─────────────────────────────────────────────────────────────┐│
│  │                    Go Backend Binary                        ││
│  │  ┌─────────────┐  ┌─────────────┐  ┌─────────────────────┐ ││
│  │  │   HTTP API  │  │  Agent Core │  │   MITM Proxy        │ ││
│  │  │   Server    │◄─►│ Orchestrator│◄─►│ (Traffic Capture)  │ ││
│  │  └─────────────┘  └─────────────┘  └─────────────────────┘ ││
│  └─────────────────────────────────────────────────────────────┘│
│  ┌─────────────────────────────────────────────────────────────┐│
│  │              Embedded Next.js Web Console                 │  │
│  └─────────────────────────────────────────────────────────────┘│
└─────────────────────────────────────────────────────────────────┘
         ▲              ▲              ▲
         │              │              │
┌────────┴──────┐ ┌─────┴─────┐ ┌─────┴─────┐
│  PostgreSQL   │ │  LLM APIs │ │  Security  │
│  (Knowledge   │ │  (External)│ │  Tools     │
│  Graph)       │ │            │ │  (nmap,    │
└───────────────┘ └───────────┘ │  metasploit│
                              └───────────┘
```

## Multi-Agent Architecture

Cozen splits the penetration testing lifecycle across specialized sub-agents:

| Agent | Purpose | Lifecycle |
|-------|---------|-----------|
| **Goals** | Translate plain-language → structured objectives | Run once at start |
| **Planner** | Read graph, create prioritized intents | Runs each cycle |
| **Worker** (×3) | Execute tools, write to graph | Long-running, claim intents |
| **Chat** | Human monitoring & intervention | WebSocket-based, persistent |
| **Reporter** | Compile findings into report | Run on completion |
| **Retester** | Re-verify vulnerabilities | Run after Reporter |

## Features

- **Standalone Go Binary**: Single executable with embedded Next.js console
- **External LLM Integration**: Connect to DeepSeek, OpenAI, Anthropic via APIs
- **Shared Knowledge Graph**: PostgreSQL database for storing discovered assets, credentials, vulnerabilities
- **MITM Proxy**: Built-in traffic interception and logging
- **Multi-language Support**: English, Mandarin, Korean, Spanish, Japanese
- **Isolated Shell Execution**: Workers run tools in isolated environments
- **Real-time Monitoring**: WebSocket-based chat and progress updates

## Quick Start

### Prerequisites

- Go 1.21+
- PostgreSQL 14+
- Node.js 18+ (for Next.js console development)
- Docker (optional, for containerized deployment)

### Local Development

1. **Clone the repository**:
   ```bash
   git clone https://github.com/morrisraybrooks/cozen
   cd cozen
   ```

2. **Set up PostgreSQL**:
   ```bash
   # Using Docker (recommended)
   docker-compose up -d postgres
   
   # Or local installation
   createdb cozen
   createuser cozen
   ```

3. **Run database migrations**:
   ```bash
   make migrate
   ```

4. **Build and run**:
   ```bash
   make dev
   ```

5. **Access the console**:
   Open http://localhost:8080 in your browser

### Docker Deployment

```bash
# Build and start all services
make docker-up

# View logs
make docker-logs

# Stop services
make docker-down
```

## Configuration

Copy `config.yaml.example` to `config.yaml` and update the settings:

```yaml
server:
  host: localhost
  port: 8080

database:
  host: localhost
  port: 5432
  database: cozen
  user: cozen
  password: cozen
  sslmode: disable

proxy:
  host: localhost
  port: 8081
  cert_path: certs/proxy.crt
  key_path: certs/proxy.key
  enable_https: true

agents:
  worker_count: 3
  max_intents_per_cycle: 4
  cycle_interval_seconds: 10
  
  llm_endpoints:
    openai: https://api.openai.com/v1
    anthropic: https://api.anthropic.com/v1
    deepseek: https://api.deepseek.com/v1
  
  llm_api_keys:
    openai: "your-api-key"
    anthropic: "your-api-key"
    deepseek: "your-api-key"
```

**Note**: Store API keys in environment variables or a secrets manager in production.

## Project Structure

```
cozen/
├── cmd/
│   └── cozen/
│       └── main.go                 # Entry point
├── internal/
│   ├── agent/                      # Multi-agent system
│   │   ├── core/                   # Agent interfaces and orchestrator
│   │   ├── goals/                  # Goals Agent
│   │   ├── planner/                # Planner Agent
│   │   ├── worker/                 # Worker Agents
│   │   ├── chat/                   # Chat Agent
│   │   ├── reporter/               # Reporter Agent
│   │   └── retester/               # Retester Agent
│   ├── api/                        # HTTP API
│   │   └── handler/                # API handlers
│   ├── db/                         # Database layer
│   ├── proxy/                      # MITM Proxy
│   └── web/                        # Embedded Next.js
│       └── console/                # Next.js console source
├── pkg/
│   ├── models/                     # Shared data models
│   └── utils/                      # Utility functions
├── migrations/                     # Database migrations
├── certs/                         # Proxy certificates
├── config.yaml                     # Configuration
├── docker-compose.yml              # Docker configuration
├── Dockerfile                      # Docker build file
├── go.mod
└── README.md
```

## API Endpoints

### Agents
- `GET /api/agents` - List all agents
- `GET /api/agents/{id}` - Get agent details
- `GET /api/agents/{id}/status` - Get agent status
- `GET /api/agents/{id}/state` - Get agent state
- `POST /api/agents/{id}/start` - Start an agent
- `POST /api/agents/{id}/stop` - Stop an agent

### Graph
- `GET /api/graph/nodes` - List nodes
- `POST /api/graph/nodes` - Create node
- `GET /api/graph/nodes/{id}` - Get node
- `GET /api/graph/edges` - List edges
- `POST /api/graph/edges` - Create edge

### Tasks
- `GET /api/tasks` - List tasks
- `POST /api/tasks` - Create task
- `GET /api/tasks/{id}` - Get task

### Proxy
- `GET /api/proxy/captures` - List captured traffic
- `GET /api/proxy/captures/{id}` - Get capture details
- `GET /api/proxy/search` - Search captured traffic

### Chat
- `WS /api/chat` - WebSocket for real-time chat

### Reports
- `GET /api/reports` - List reports
- `GET /api/reports/{id}` - Get report
- `POST /api/reports/generate` - Generate report

## Supported Security Tools

Cozen can execute standard cybersecurity tools:
- **Network Scanning**: nmap, masscan
- **Vulnerability Scanning**: nikto, openvas
- **Exploitation**: metasploit-framework
- **Password Attacks**: hydra, john
- **Web Testing**: burpsuite, sqlmap, dirb
- **Privilege Escalation**: linpeas, winpeas
- **Post-Exploitation**: mimikatz, bloodhound

## Knowledge Graph Schema

The knowledge graph stores:
- **Assets**: Hosts, networks, services, users, groups
- **Credentials**: Username/password combinations, SSH keys, tokens
- **Vulnerabilities**: CVEs, misconfigurations, weak passwords
- **Findings**: Discovered issues with severity ratings
- **Tasks**: Agent tasks and their status
- **Intents**: High-level objectives broken into actionable items
- **Goals**: Operator-defined objectives

## Contributing

1. Fork the repository
2. Create a feature branch
3. Make your changes
4. Run tests: `make test`
5. Submit a pull request

## License

This project is licensed under the MIT License.

## Security

**Important**: This tool is designed for **authorized penetration testing only**. Always ensure you have proper authorization before using Cozen against any system.

- Never use on systems you don't own or have permission to test
- All traffic is logged and stored in the database
- API keys and credentials should be protected
- Use HTTPS for all external communications

## Roadmap

- [ ] Complete Phase 1: Foundation (Go backend, PostgreSQL, basic API)
- [ ] Phase 2: Knowledge Graph (Full CRUD, query interface)
- [ ] Phase 3: Agent Core (Orchestrator, message bus)
- [ ] Phase 4: Goals + Planner Agents
- [ ] Phase 5: Worker Agent with tool execution
- [ ] Phase 6: Embedded Next.js Console
- [ ] Phase 7: MITM Proxy
- [ ] Phase 8: Chat Agent
- [ ] Phase 9: Reporter + Retester Agents
- [ ] Phase 10: i18n Support
- [ ] Phase 11: Security Hardening
- [ ] Phase 12: Performance Optimization
