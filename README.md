# s3ctl

A tool for managing S3 bucket versions and tombstones, with capabilities for restoring buckets to a specific point in time and cleaning up stale delete markers.

## Overview

This tool provides two main functionalities:

1. **Restore**: Restore a bucket to a specific point in time by deleting versions created after that timestamp.
2. **Cleanup Tombstones**: Remove stale delete markers (tombstones) that have no live versions.

## Prerequisites

- An S3-compatible storage system (e.g., MinIO, AWS S3)
- Properly configured environment variables

## Environment Variables

The following environment variables must be set:

| Variable         | Description                            |
|------------------|----------------------------------------|
| `S3_ENDPOINT`    | S3 endpoint (e.g., `localhost:9000`)   |
| `S3_ACCESS_KEY`  | S3 access key                          |
| `S3_SECRET_KEY`  | S3 secret key                          |
| `S3_BUCKET`      | S3 bucket name                         |
| `S3_USE_SSL`     | Whether to use SSL (`true`/`false`, default: `false`) |

## Usage

### Setup

To set up test data and generate a restore timestamp:

```bash
go run test/main.go setup
```

This will:

1. Create a test bucket
2. Create initial objects
3. Wait for a configurable duration
4. Take a snapshot
5. Modify objects
6. Print the bucket name and restore timestamp

### Restore

To restore a bucket to a specific point in time:

```bash
export RESTORE_TIMESTAMP="2023-01-01T00:00:00Z"
s3ctl restore
```

The restore command will:

1. List all versions of objects in the bucket
2. Delete versions created after the specified timestamp
3. Restore the bucket to the state at the specified timestamp

### Cleanup Tombstones

To remove stale delete markers:

```bash
s3ctl cleanup-tombstones
```

The cleanup command will:

1. Scan the bucket for objects with delete markers
2. Identify objects that have no live versions
3. Delete the stale delete markers

## Commands

### `restore`

Restore a bucket to a specific point in time.

**Options:**

- `-dry-run`: Only show what would be restored (default: `true`)

### `cleanup-tombstones`

Delete stale delete markers (tombstones) with no live versions.

**Options:**

- `-dry-run`: Only show what would be deleted (default: `true`)

## Example Workflow

1. **Set up test data:**

   ```bash
   go run test/main.go setup
   ```

   It will wait a few seconds between steps.
   Note the bucket name and restore timestamp from the output.

2. **Restore the bucket:**

   ```bash
   export S3_BUCKET="your-bucket-name"
   export RESTORE_TIMESTAMP="2023-01-01T00:00:00Z"
   s3ctl restore
   ```

3. **Clean up tombstones:**

   ```bash
   s3ctl cleanup-tombstones
   ```

## CI Setup

The CI workflow can be set up as follows:

1. **Setup and restore verification:**
   - Run `go run test/main.go setup` to create a new test bucket in versioning mode and create test objects
   - The command will print a timestamp that can be used with `s3ctl restore`
   - Execute `s3ctl restore` with the printed timestamp
   - Verify the correctness of the restore command using `go run test/main.go verify-restore`

2. **Tombstone cleanup verification:**
   - Setup a new test bucket for tombstone cleanup testing
   - Run `s3ctl cleanup-tombstones` command
   - Verify the cleanup functionality using `go run test/main.go verify-tombstone`

---

## Local MinIO with Docker Compose

A basic MinIO server is included for local testing.

### Quick start

1. Copy the environment template and adjust credentials if desired:
   
   ```bash
   cp .env.example .env
   ```

2. Start MinIO:
   
   ```bash
   docker compose up -d
   ```

3. Access endpoints:
   - MinIO Console: http://localhost:9001 (login with MINIO_ROOT_USER/MINIO_ROOT_PASSWORD)
   - S3 API endpoint: http://localhost:9000

### Using with this project

Export variables so the tools/tests can talk to MinIO:

```bash
export S3_ENDPOINT=localhost:9000
export S3_ACCESS_KEY=${MINIO_ROOT_USER:-minioadmin}
export S3_SECRET_KEY=${MINIO_ROOT_PASSWORD:-minioadmin123}
export S3_USE_SSL=false
```

Then follow the steps in the Usage section above (e.g., `go run test/main.go setup`).

To stop/remove the stack:

```bash
docker compose down
```
