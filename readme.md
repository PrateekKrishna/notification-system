# Notification System

A system that sends notifications by **email**, **SMS** and **WhatsApp**. It respects each user's channel preferences, keeps accepting requests while messages are being sent in the background, and retries failed messages automatically.

| | |
|---|---|
| **Backend** | Go 1.24, three services built with Gin and GORM |
| **Frontend** | React 19, Vite, Tailwind CSS |
| **Data and messaging** | PostgreSQL, RabbitMQ, Redis |
| **Providers** | Gmail (email), Twilio (SMS and WhatsApp) |

**[Try the live demo](https://notification-system-sigma.vercel.app)**. It comes with three sample users, such as `demo-asha`. Messages are logged, not sent, and the first visit can be slow while the free servers wake up.

**New to backend systems?** Begin with [New to this? Start here](#new-to-this-start-here). It explains every idea from scratch.

## Contents

- [New to this? Start here](#new-to-this-start-here)
- [Architecture](#architecture)
- [Run it locally](#run-it-locally)
- [Try it with real commands](#try-it-with-real-commands)
- [API reference](#api-reference)
- [How retries work](#how-retries-work)
- [Data model](#data-model)
- [Configuration](#configuration)
- [Project structure](#project-structure)
- [Deployment](#deployment)
- [Command reference](#command-reference)
- [Troubleshooting](#troubleshooting)
- [Design decisions](#design-decisions)
- [Limitations](#limitations)

## New to this? Start here

This part assumes no knowledge of backend systems. If you already know about queues and microservices, skip to [Architecture](#architecture).

### 1. The problem

Imagine an online shop that sends an email after each order. The simplest code sends the email while the customer waits:

```text
Customer clicks Buy → save order → send email → show "Thank you"
```

This causes three problems:

- **It is slow.** The customer waits for the email provider.
- **It is fragile.** If the provider is down, the order page may show an error, or the email may be lost.
- **It copes badly with rushes.** A thousand orders at once means a thousand emails at once.

This project solves them by separating *accepting* a notification from *sending* it.

### 2. A restaurant comparison

| Restaurant | This system | Job |
|---|---|---|
| Waiter | **Notification Service** | Takes the order, checks it and answers quickly |
| Ticket rail | **RabbitMQ** | Holds orders until someone is free |
| Cook | **Sender Service** | Works through the orders in the background |
| Customer notes ("no nuts") | **User Preference Service** | Remembers what each person wants |
| Order book | **PostgreSQL** | Permanent record of every order |
| Doorman with a counter | **Redis** | Stops one person flooding the restaurant |

The waiter does not stand in the kitchen while your food cooks. In the same way, this system replies "accepted" at once and sends the message a moment later.

### 3. What is an API?

An **API** is how programs talk to each other. One program sends a **request** and gets back a **response**, usually as text in a format called **JSON**. Each response has a status code:

| Code | Meaning | Example here |
|---|---|---|
| `200` | OK | Preferences saved |
| `201` | Created | User registered |
| `202` | Accepted, will be done later | Notification queued |
| `400` | The request has a problem | User has not opted in to SMS |
| `404` | Not found | No such user |
| `429` | Too many requests | Rate limit reached |
| `500` | Something broke on the server | Database unavailable |

`202` is the interesting one. It means "we have your request", not "the message has been sent".

### 4. What is a microservice?

A **microservice** is a small program with one main job. This system has three. If the sender stops, users can still register and new notifications can still be accepted. They wait in the queue until it returns.

The cost is more moving parts. A small app is often better as a single program.

### 5. What is a message queue?

A **queue** is a waiting line for work. One program (the **producer**) adds messages, and another (the **consumer**) takes them out. **RabbitMQ** is the program that runs the queue.

When the consumer finishes a message, it sends an **acknowledgement**, or **ack**. If it crashes before the ack, RabbitMQ gives the message out again, so work is not forgotten.

Only the notification's ID travels through the queue. The full details stay in the database.

### 6. What does each data store do?

| Tool | What it is | Used here for |
|---|---|---|
| **PostgreSQL** | A database that stores data on disk in tables | Users, preferences and the history of every notification |
| **Redis** | A very fast store that keeps data in memory | Counting requests for the rate limit |
| **RabbitMQ** | A message queue | Notifications waiting to be sent or retried |

### 7. What is rate limiting?

A **rate limit** stops one visitor from sending too many requests. Here, each IP address can make 20 notification requests per minute. After that, the service answers `429` until the next minute.

Redis keeps one counter per address per minute. Think of a doorman who starts a fresh tally every minute.

### 8. What is a retry with backoff?

Many failures are temporary: a network glitch, or a provider restarting. Trying again usually helps, but trying again *immediately* can make an overloaded provider worse.

**Backoff** means waiting longer each time. This system waits 5 seconds, then 30 seconds, then 2 minutes. If the message still fails after that, it is marked `FAILED`.

### 9. Putting it together: the life of one notification

```mermaid
sequenceDiagram
    actor You
    participant N as Notification Service
    participant DB as PostgreSQL
    participant Q as RabbitMQ
    participant S as Sender Service
    participant P as Gmail or Twilio
    You->>N: Send "Hello!" to asha by email
    N->>N: Within the rate limit?
    N->>DB: Has asha turned on email?
    DB-->>N: Yes
    N->>DB: Save notification as PENDING
    N->>Q: Add its ID to the queue
    N-->>You: 202 Accepted
    Q->>S: Here is a notification ID
    S->>DB: Load the details
    S->>S: Check preferences again
    S->>P: Send the message
    P-->>S: OK
    S->>DB: Mark as SENT
    S-->>Q: Ack, finished
```

You get your answer in the middle of this diagram. Everything after `202 Accepted` happens in the background.

### 10. What are Docker and Docker Compose?

**Docker** runs programs in isolated boxes called **containers**, so you do not have to install PostgreSQL, RabbitMQ and Redis yourself. **Docker Compose** starts several containers together from one file, [`docker-compose.yml`](docker-compose.yml).

### Glossary

| Word | Meaning |
|---|---|
| **Ack** | A consumer telling the queue that a message is finished |
| **Asynchronous** | Done later, without making the caller wait |
| **Backoff** | Waiting longer between each retry |
| **Consumer / producer** | A program that takes messages from, or adds them to, a queue |
| **Container** | An isolated box that runs a program with everything it needs |
| **Dead-lettering** | RabbitMQ moving an expired or rejected message to another queue |
| **Dry run** | Going through every step without really sending anything |
| **Endpoint** | One address of an API, such as `/v1/users` |
| **Environment variable** | A setting given to a program from outside its code |
| **Goroutine** | A lightweight task that Go can run alongside others |
| **Opt-in** | A user choosing to receive messages on a channel |
| **TTL** | Time to live: how long something is kept before it expires |

### Suggested reading order

1. [Run it locally](#run-it-locally) and send a notification from the web page.
2. Follow [Try it with real commands](#try-it-with-real-commands), and watch a message fail and retry.
3. Read [`internal/models/models.go`](internal/models/models.go) for the data.
4. Read `sendNotificationHandler` in [`cmd/notification_service/main.go`](cmd/notification_service/main.go), then `processMessage` in [`cmd/sender_service/main.go`](cmd/sender_service/main.go).
5. Read [`internal/queue/queue.go`](internal/queue/queue.go) for the retry queues.

## Architecture

```mermaid
flowchart TB
    UI[React frontend :5173]
    UP[User Preference Service :8081]
    NS[Notification Service :8082]
    SS[Sender Service<br/>background worker]
    PG[(PostgreSQL)]
    RD[(Redis)]
    MQ[[RabbitMQ]]
    EXT[Gmail / Twilio]
    UI -->|users and preferences| UP
    UI -->|send| NS
    UP --> PG
    NS -->|rate limit| RD
    NS -->|check opt-in, save log| PG
    NS -->|publish ID| MQ
    MQ -->|consume| SS
    SS -->|schedule retry| MQ
    SS -->|check opt-in again| UP
    SS -->|update status| PG
    SS -->|send| EXT
```

| Service | Port | Responsibility |
|---|---|---|
| [User Preference Service](cmd/user_preference_service/main.go) | 8081 | Registers users and stores which channels they turned on |
| [Notification Service](cmd/notification_service/main.go) | 8082 | Applies the rate limit, checks the request, saves it and queues it |
| [Sender Service](cmd/sender_service/main.go) | None | Takes notifications from the queue, sends them and retries failures |

## Run it locally

You need [Docker](https://docs.docker.com/get-docker/) (running), [Go](https://go.dev/dl/) 1.24.5 or newer, and [Node.js](https://nodejs.org/) 20.19 or 22.12 and newer. The start script is written for macOS and Linux.

```bash
git clone https://github.com/PrateekKrishna/notification-system.git
cd notification-system
./start_dev.sh
```

The script creates `.env` if it is missing, starts the databases, builds and starts the Go services, installs the frontend packages and starts the website. The first run takes longer because it downloads everything. Press **Ctrl+C** to stop it all. Your data is kept for next time.

If you already have PostgreSQL on port 5432, choose another port:

```bash
POSTGRES_PORT=5433 ./start_dev.sh
```

| What | Address | Login |
|---|---|---|
| **Website** | http://localhost:5173 | None |
| **User Preference API** | http://localhost:8081 | None |
| **Notification API** | http://localhost:8082 | None |
| **RabbitMQ dashboard** | http://localhost:15672 | `user` / `password` |
| **Database viewer (Adminer)** | http://localhost:8080 | System `PostgreSQL`, server `postgres`, user `user`, password `password`, database `notifications_db` |

These logins are for local use only.

**Nothing is really sent by default.** `DRY_RUN` is on in `.env`, so messages are logged instead. To send real ones, see [Configuration](#configuration).

## Try it with real commands

Start the system, then run these in a second terminal.

**1. Register a user**

```bash
curl -X POST localhost:8081/v1/users -H 'Content-Type: application/json' \
  -d '{"id":"asha","name":"Asha","email":"asha@example.com","phone_number":"+10000000000"}'
```

**2. Try to send an email.** It is refused, because Asha has not opted in yet.

```bash
curl -X POST localhost:8082/v1/notifications -H 'Content-Type: application/json' \
  -d '{"user_id":"asha","type":"email","message":"Hello!","recipient":"asha@example.com"}'
```

```json
{"error":"User does not exist or has not enabled this notification type"}
```

**3. Turn on email**

```bash
curl -X PUT localhost:8081/v1/users/asha/preferences -H 'Content-Type: application/json' \
  -d '[{"channel":"email","enabled":true},{"channel":"sms","enabled":false}]'
```

**4. Run the command from step 2 again.** This time it is accepted:

```json
{"log_id":1,"status":"Notification accepted"}
```

**5. Watch a message fail and retry.** In dry-run mode, a recipient that starts with `fail` simulates a provider error:

```bash
curl -X POST localhost:8082/v1/notifications -H 'Content-Type: application/json' \
  -d '{"user_id":"asha","type":"email","message":"Hello!","recipient":"fail@example.com"}'
```

The first terminal shows each attempt. These lines are shortened:

```text
Send failed, will retry   log_id=2  retry=1  delay=5s
Send failed, will retry   log_id=2  retry=2  delay=30s
Send failed, will retry   log_id=2  retry=3  delay=2m0s
Giving up on notification log_id=2  retries=3
Finished processing       log_id=2  status=FAILED
```

**6. See the history**

```bash
docker compose exec postgres psql -U user -d notifications_db \
  -c "select id, user_id, type, recipient, status from notification_logs order by id"
```

```text
 id | user_id | type  |    recipient     | status
----+---------+-------+------------------+--------
  1 | asha    | email | asha@example.com | SENT
  2 | asha    | email | fail@example.com | FAILED
```

## API reference

### User Preference Service (port 8081)

| Method | Endpoint | What it does |
|---|---|---|
| `POST` | `/v1/users` | Register a user. `id` and `email` are required |
| `GET` | `/v1/users` | List all users with their preferences |
| `GET` | `/v1/users/:id` | Get one user. Preferences are not filled in here |
| `GET` | `/v1/users/:id/preferences` | Get a user's preferences |
| `PUT` | `/v1/users/:id/preferences` | Replace **all** of a user's preferences |

### Notification Service (port 8082)

| Method | Endpoint | What it does |
|---|---|---|
| `POST` | `/v1/notifications` | Queue a notification. Limited to 20 requests per minute per IP address |

| Field | Rules |
|---|---|
| `user_id` | Required. The user must have turned on this channel |
| `type` | Required. `email`, `sms` or `whatsapp` |
| `message` | Required. Up to 1,600 characters |
| `recipient` | Required. Email address, or phone number with country code |

There is no endpoint for checking a notification's status yet. Look in the `notification_logs` table.

## How retries work

```mermaid
stateDiagram-v2
    [*] --> PENDING: accepted and saved
    PENDING --> SENT: provider accepted it
    PENDING --> SKIPPED: user has opted out
    PENDING --> RETRYING: attempt failed
    RETRYING --> SENT: a retry worked
    RETRYING --> SKIPPED: user has opted out
    RETRYING --> FAILED: third retry failed
    SENT --> [*]
    SKIPPED --> [*]
    FAILED --> [*]
```

A notification can also go straight to `FAILED` if it cannot be added to the queue.

The sender does not sit and wait between attempts. It uses RabbitMQ as a timer:

1. Three extra queues hold waiting messages: `notifications.retry.5s`, `notifications.retry.30s` and `notifications.retry.2m0s`.
2. When a send fails, the sender puts the message in the next one, with a header counting the attempts.
3. Nothing reads those queues. When a message's time runs out, RabbitMQ **dead-letters** it back to the main queue.
4. The sender picks it up and tries again.

Waiting messages therefore survive a sender restart and do not hold up other notifications.

## Data model

```mermaid
erDiagram
    users ||--o{ preferences : has
    users {
        string id PK
        string name
        string email
        string phone_number
    }
    preferences {
        uint id PK
        string user_id FK
        string channel
        bool enabled
    }
    notification_logs {
        uint id PK
        string user_id
        string type
        string message
        string recipient
        string status
    }
```

The services create these tables when they start. `notification_logs.user_id` holds a user's ID, but the database does not enforce the link.

## Configuration

Locally, the Sender Service reads settings from `.env`. The defaults work for a dry run.

### Sending real messages

1. **Email:** turn on 2-Step Verification for a Google account, create an [app password](https://support.google.com/accounts/answer/185833), and set `GMAIL_ADDRESS` and `GMAIL_APP_PASSWORD`.
2. **SMS and WhatsApp:** create a [Twilio](https://www.twilio.com/) account and set the four `TWILIO_` variables. Twilio may charge for messages.
3. Set `DRY_RUN="false"` and restart.

Never commit `.env`. Git already ignores it.

### All settings

| Variable | Used by | Purpose |
|---|---|---|
| `DRY_RUN` | Sender | `true` logs messages instead of sending them. **Off if unset** |
| `GMAIL_ADDRESS`, `GMAIL_APP_PASSWORD` | Sender | Gmail login for email |
| `TWILIO_ACCOUNT_SID`, `TWILIO_AUTH_TOKEN` | Sender | Twilio login |
| `TWILIO_PHONE_NUMBER` | Sender | Number that sends SMS |
| `TWILIO_WHATSAPP_NUMBER` | Sender | WhatsApp sender, such as `whatsapp:+14155238886` |
| `USER_PREF_SERVICE_URL` | Sender | Address of the User Preference Service |
| `DATABASE_URL` | All Go services | PostgreSQL connection |
| `RABBITMQ_URL` | Notification, Sender | RabbitMQ connection |
| `REDIS_URL` | Notification | Redis connection |
| `TRUSTED_PROXIES` | Notification | Proxies allowed to report a visitor's IP address |
| `CLIENT_IP_HEADER` | Notification | Header in which the hosting platform reports the visitor's IP address, such as `X-Real-IP` on Railway. Takes priority over `TRUSTED_PROXIES` |
| `PORT` | User Preference, Notification | Port to listen on |
| `VITE_USER_PREF_API_URL`, `VITE_NOTIFICATION_API_URL` | Frontend | Public addresses of the two APIs |
| `VITE_DEMO_MODE` | Frontend | `true` at build time shows a notice asking visitors to use made-up details |

Only the Sender Service reads `.env`. Set variables for the other services in the shell or on your hosting platform. The start script sets `DATABASE_URL` itself.

## Project structure

```text
cmd/
  user_preference_service/   Users and preferences API
  notification_service/      Accepts notifications, applies the rate limit
  sender_service/            Sends notifications and handles retries
internal/
  models/                    Data types shared by the services
  queue/                     RabbitMQ queues and retry delays
  utils/                     Shared helpers
frontend/                    React website
Dockerfile.*                 One image for each Go service
docker-compose.yml           PostgreSQL, RabbitMQ, Redis and Adminer for local use
start_dev.sh                 Starts everything locally
```

## Deployment

The [live demo](https://notification-system-sigma.vercel.app) runs entirely on free plans:

| Part | Where it runs |
|---|---|
| User Preference, Notification and Sender services | [Railway](https://railway.com) |
| Website | [Vercel](https://vercel.com), with `frontend` as the root directory |
| PostgreSQL | [Neon](https://neon.com) |
| Redis | [Upstash](https://upstash.com) |
| RabbitMQ | [CloudAMQP](https://www.cloudamqp.com) |

Railway and Vercel redeploy after every push to `main`.

The project can also run on any platform that supports Docker. The notes in [`railway-deploy-notes.txt`](railway-deploy-notes.txt) describe hosting all seven parts on Railway, which needs a paid plan.

1. Create PostgreSQL, Redis and RabbitMQ.
2. Create four services from this repository, with the repository root as the build folder:

| Service | Dockerfile | Variables |
|---|---|---|
| User Preference | `Dockerfile.user-preference` | `DATABASE_URL` |
| Notification | `Dockerfile.notification` | `DATABASE_URL`, `RABBITMQ_URL`, `REDIS_URL`, `CLIENT_IP_HEADER` or `TRUSTED_PROXIES` |
| Sender | `Dockerfile.sender` | `DATABASE_URL`, `RABBITMQ_URL`, `USER_PREF_SERVICE_URL`, `DRY_RUN`, provider logins |
| Frontend | `frontend/Dockerfile` | `VITE_USER_PREF_API_URL`, `VITE_NOTIFICATION_API_URL` |

Hosted databases and queues use encrypted addresses: `rediss://` for Redis and `amqps://` for RabbitMQ.

Before making it public:

- **Set `DRY_RUN=true` for a demo.** The APIs have no login, so otherwise anyone could send messages from your accounts.
- **Tell the rate limiter how to find visitors' addresses.** On Railway, set `CLIENT_IP_HEADER=X-Real-IP`. Elsewhere, set `TRUSTED_PROXIES` to your platform's proxy range. Without either, visitors are counted by the proxy's address instead of their own.
- **Turn on automatic restarts.** The Notification and Sender services exit if they lose RabbitMQ, so that the platform restarts them with a new connection.

## Command reference

| Command | What it does |
|---|---|
| `./start_dev.sh` | Starts everything locally |
| `go test ./...` | Runs the backend tests |
| `go vet ./...` | Checks the Go code for common mistakes |
| `cd frontend && npm run lint` | Checks the frontend code |
| `cd frontend && npm run build` | Builds the website for production |
| `docker compose exec rabbitmq rabbitmqctl list_queues name messages` | Shows how many messages are waiting |
| `docker compose down` | Stops the databases and keeps their data |
| `docker compose down -v` | Stops the databases and **deletes their data** |

## Troubleshooting

| Problem | What to do |
|---|---|
| `Cannot connect to the Docker daemon` | Start Docker Desktop and wait until it is ready |
| `port is already allocated` or `address already in use` | Another program uses that port. For 5432, set `POSTGRES_PORT` as shown above. For others, stop the other program |
| "User does not exist or has not enabled this notification type" | Register the user, then turn on that channel |
| Status is `SENT` but nothing arrived | Check whether `DRY_RUN` is on. Otherwise look in the provider's dashboard, because `SENT` means only that the provider accepted it |
| Status stays `PENDING` | Check that the Sender Service is running |
| `429 Too Many Requests` | Wait for the next minute |

## Design decisions

- **Accept first, send later.** Callers never wait for Gmail or Twilio, and a slow provider does not slow down the API.
- **Check preferences twice.** The user may opt out while a message is waiting, so the sender checks again just before sending.
- **Limit work in progress.** The sender handles at most 20 notifications at once, so a large backlog cannot overwhelm it.
- **Durable messages.** Queues and messages are saved to disk, so they are designed to survive a RabbitMQ restart.
- **Fixed-window rate limit.** One Redis counter per address per minute is simple and fast. The trade-off is that someone can send 20 requests at the end of one minute and 20 more at the start of the next.

## Limitations

- **There is no login.** Anyone who can reach the APIs can list users, change preferences and send notifications.
- **Duplicates are possible.** If the sender stops after a provider accepts a message but before the status is saved, the message is sent again.
- **A notification can get stuck.** If the Notification Service stops between saving a notification and queueing it, it stays `PENDING`. An outbox table would solve this.
- **The services share one database,** so they are not fully independent.
- **`SENT` is not proof of delivery.** Delivery reports from providers are not collected.
