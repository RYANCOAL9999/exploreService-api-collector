# Explore API Gateway (Service Orchestrator)

A high-performance API Gateway and Edge BFF (Backend-for-Frontend) service built in Go using the Gin web framework and gRPC protocols. This service acts as the orchestration layer that coordinates the primary Matchmaking Engine (`exploreService`) and the High-Velocity Cache Layer (`cacheService`) to handle high-concurrency traffic across massive user bases (designed for 15M+ users).

## Core Architectural & Scalability Decisions

### 1. High-Velocity Ingestion & Write Offloading (AWS Kafka Pipeline)
* **The Problem**: Directly persisting heavy write traffic (User Matchmaking Decisions) into relational databases under high-concurrency loops causes immediate I/O synchronization bottlenecks and hardware degradation.
* **The Architecture**: The gateway offloads real-time state mutations by bypassing immediate database persistence during peak hours. Inbound decisions are instantly appended to the high-velocity cache layer (`AppendNewLikeToCache`). 
* **Data Migration**: The architectural design delegates massive database state synchronization to an asynchronous data pipeline via **AWS Kafka**, running batched data migrations during off-peak windows (2:00 AM - 5:00 AM), safeguarding core database uptime.

### 2. High-Scale Memory Pagination (In-Memory Token Cursor)
* **The Problem**: Querying historical data directly from relational engines via `ListLikedYou` for users with massive histories (e.g., millions of records) causes expensive table scans and connection pool starvation.
* **The Architecture**: `ListNewLikedYouHandler` fetches fresh, transient activity records directly from Redis. It implements an isolated, **In-Memory Cursor Pagination algorithm** using explicit token slices (`pbLikers[startIndex:]`). 
* **Automated Lifecycle**: To maintain a lean memory footprint, data aged past the active window is detached from Redis and processed via custom automated background Cron batch jobs on the host machines.

### 3. Dual-Channel Fallback Counter (Resilient Ingestion)
* **Cache-First Routing**: For counting metrics (`GetLikedYouCountHandler`), the gateway enforces a strict fallback loop. It targets the Redis cache first (`GetLikedYouCount`) to deliver sub-millisecond responses.
* **Database Resiliency**: If the cache channel faces a transient failure or a cache miss, the routing engine automatically triggers an alternative path, executing a gRPC fallback query down to the PostgreSQL database (`CountLikedYou`), ensuring high system availability.

## System Topology & Endpoints

The Gateway consolidates distributed microservice protocols into clean, versioned RESTful JSON boundaries on port `8080`:

* **`POST /api/v1/decision`**: Accepts matchmaking input, manages real-time mutual match verification, auto-evicts mutual pairs from the cache loop upon detection, and coordinates deferred asynchronous persistence.
* **`GET /api/v1/liked-you/count`**: Implements the high-speed Cache-First / DB-Fallback counter pattern.
* **`GET /api/v1/liked-you/new`**: Serves memory-isolated token pagination over transient Redis cache slices.
* **`GET /api/v1/liked-you/list`**: Routes deep pagination tokens down to historical cold-storage PostgreSQL engines.

## Environment & Launch

### Prerequisites
* Go 1.22 or higher
* Downstream services (`exploreService` on port `50051`, `cacheService` on port `50052`)

### Running the Gateway
```bash
docker-compose up --build
```
Or locally: go run main.go (requires .env setup).

