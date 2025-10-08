package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"strconv"
	"time"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
)

type S3Config struct {
	Endpoint string
	Access   string
	Secret   string
	UseSSL   bool
}

func main() {
	cfg := loadConfigFromEnv()

	ctx := context.Background()
	client, err := minio.New(cfg.Endpoint, &minio.Options{
		Creds:  credentials.NewStaticV4(cfg.Access, cfg.Secret, ""),
		Secure: cfg.UseSSL,
	})
	if err != nil {
		log.Fatalf("❌ Failed to create S3 client: %v", err)
	}

	// Create unique bucket
	bucketName := fmt.Sprintf("s3ctl-test-%d", time.Now().Unix())
	err = client.MakeBucket(ctx, bucketName, minio.MakeBucketOptions{})
	if err != nil {
		log.Fatalf("❌ Failed to create bucket: %v", err)
	}

	fmt.Printf("✅ Created test bucket: %s\n", bucketName)

	// --- Enable versioning ---
	versionCfg := minio.BucketVersioningConfiguration{
		Status: "Enabled",
	}
	err = client.SetBucketVersioning(ctx, bucketName, versionCfg)
	if err != nil {
		log.Fatalf("❌ Failed to enable versioning on bucket: %v", err)
	}

	// Verify
	state, err := client.GetBucketVersioning(ctx, bucketName)
	if err != nil {
		log.Fatalf("❌ Failed to verify versioning status: %v", err)
	}
	if state.Status != "Enabled" {
		log.Fatalf("❌ Versioning is not enabled (status: %v)", state.Status)
	}
	fmt.Println("✅ Bucket versioning enabled and verified.")

	// --- Upload test data ---
	objectNames := []string{
		"restore-basic",
		"restore-deleted-after-snapshot",
		"restore-archived",
		"restore-multi-version",
		"restore-latest-only",
		"cleanup-tombstone-single",
		"cleanup-tombstone-no-versions",
		"cleanup-archived-marker",
		"mixed-case",
		"noop-test",
	}

	for _, name := range objectNames {
		content := fmt.Sprintf("This is test data for %s at %s\n", name, time.Now().Format(time.RFC3339))
		_, err := client.PutObject(ctx, bucketName, name,
			mustReader(content), int64(len(content)), minio.PutObjectOptions{ContentType: "text/plain"})
		if err != nil {
			log.Fatalf("❌ Failed to upload object %s: %v", name, err)
		}
		fmt.Printf("📦 Uploaded: %s\n", name)
	}

	// --- Simulate deletes to create tombstones ---
	fmt.Println("🔄 Simulating deletions (to create tombstones)...")
	for _, name := range objectNames[:3] {
		err := client.RemoveObject(ctx, bucketName, name, minio.RemoveObjectOptions{})
		if err != nil {
			log.Printf("⚠️ Failed to delete object %s: %v", name, err)
		} else {
			fmt.Printf("🪦 Created tombstone for: %s\n", name)
		}
	}

	fmt.Println("\n✅ Test data prepared successfully.")
	fmt.Printf("Bucket: %s\n", bucketName)
	fmt.Println("You can now run:")
	fmt.Printf("  RESTORE_TIMESTAMP=$(date -u +%%Y-%%m-%%dT%%H:%%M:%%SZ) S3_BUCKET=%s go run main.go restore --dry-run=true\n", bucketName)
	fmt.Printf("  S3_BUCKET=%s go run main.go cleanup-tombstones --dry-run=true\n", bucketName)
}

// --- Helpers ---

func mustReader(s string) *os.File {
	tmp, err := os.CreateTemp("", "s3obj-*")
	if err != nil {
		log.Fatalf("Failed to create temp file: %v", err)
	}
	_, _ = tmp.WriteString(s)
	_, _ = tmp.Seek(0, 0)
	return tmp
}

func loadConfigFromEnv() S3Config {
	endpoint := os.Getenv("S3_ENDPOINT")
	access := os.Getenv("S3_ACCESS_KEY")
	secret := os.Getenv("S3_SECRET_KEY")
	useSSLStr := os.Getenv("S3_USE_SSL")

	if endpoint == "" || access == "" || secret == "" {
		log.Fatal("Missing environment variables: S3_ENDPOINT, S3_ACCESS_KEY, S3_SECRET_KEY")
	}

	useSSL, err := strconv.ParseBool(useSSLStr)
	if err != nil {
		useSSL = false
	}

	return S3Config{
		Endpoint: endpoint,
		Access:   access,
		Secret:   secret,
		UseSSL:   useSSL,
	}
}
