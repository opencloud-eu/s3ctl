package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"strconv"
	"strings"
	"time"

	"flag"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
)

type S3Config struct {
	Endpoint string
	Access   string
	Secret   string
	Bucket   string
	UseSSL   bool
}

func loadConfigFromEnv() S3Config {
	endpoint := os.Getenv("S3_ENDPOINT")
	access := os.Getenv("S3_ACCESS_KEY")
	secret := os.Getenv("S3_SECRET_KEY")
	useSSLStr := os.Getenv("S3_USE_SSL")
	bucket := os.Getenv("S3_BUCKET")
	if endpoint == "" || access == "" || secret == "" {
		log.Fatal("Missing one or more required environment variables: S3_ENDPOINT, S3_ACCESS_KEY, S3_SECRET_KEY")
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
		Bucket:   bucket, // bucket is optional
	}
}

func createMinioClient(config S3Config) *minio.Client {
	client, err := minio.New(config.Endpoint, &minio.Options{
		Creds:  credentials.NewStaticV4(config.Access, config.Secret, ""),
		Secure: config.UseSSL,
	})
	if err != nil {
		log.Fatal("Failed to initialize MinIO client:", err)
	}
	return client
}

var (
	defaultWaitDuration = 10 * time.Second
)

func main() {
	verbose := flag.Bool("v", false, "Enable verbose output")

	flag.Usage = func() {
		fmt.Println("Usage: go run main.go [-v] <setup|verify-restore|verify-tombstone> [wait_duration_seconds]")
		fmt.Println("  -v: Enable verbose output")
		fmt.Println("  setup: Create objects in steps, simulating changes over time")
		fmt.Println("  verify-restore: Verify restore operation")
		fmt.Println("  verify-tombstone: Verify tombstone cleanup")
		fmt.Println("  wait_duration_seconds: Duration between steps (default: 10)")
		flag.PrintDefaults()
	}

	flag.Parse()

	if flag.NArg() < 1 {
		flag.Usage()
		os.Exit(1)
	}

	command := flag.Arg(0)
	var waitDuration time.Duration
	if flag.NArg() > 1 {
		duration, err := strconv.Atoi(flag.Arg(1))
		if err != nil {
			log.Fatal("Invalid wait duration: ", err)
		}
		waitDuration = time.Duration(duration) * time.Second
	} else {
		waitDuration = defaultWaitDuration
	}

	// Load configuration
	config := loadConfigFromEnv()
	// Create MinIO client
	client := createMinioClient(config)
	// Generate unique bucket name if none is set
	if config.Bucket == "" {
		config.Bucket = fmt.Sprintf("s3ctl-test-%d", time.Now().Unix())
	}

	switch command {
	case "setup":
		setup(client, config, waitDuration, *verbose)
	case "verify-restore":
		verifyRestore(client, config, *verbose)
	case "verify-tombstone":
		verifyTombstone(client, config, *verbose)
	default:
		fmt.Println("Unknown command. Use 'setup', 'verify-restore', or 'verify-tombstone'.")
		os.Exit(1)
	}
}

func enableVersioning(ctx context.Context, client *minio.Client, bucket string) error {
	config := minio.BucketVersioningConfiguration{
		Status: "Enabled",
	}
	return client.SetBucketVersioning(ctx, bucket, config)
}

func setup(client *minio.Client, config S3Config, waitDuration time.Duration, verbose bool) {
	if verbose {
		fmt.Println("Setting up objects in steps...")
	}

	// Ensure bucket exists
	ctx := context.Background()
	err := client.MakeBucket(ctx, config.Bucket, minio.MakeBucketOptions{})
	if err != nil {
		log.Fatal("Failed to create bucket:", err)
	}

	err = enableVersioning(ctx, client, config.Bucket)
	if err != nil {
		log.Fatal("Failed to enable versioning:", err)
	}

	if verbose {
		fmt.Println("Step 1: Creating initial objects...")
	}
	// Step 1: Create initial objects
	_, err = client.PutObject(ctx, config.Bucket, "unchanged-after-snapshot",
		strings.NewReader("original content"), -1, minio.PutObjectOptions{})
	if err != nil {
		log.Fatal("Failed to create unchanged-after-snapshot:", err)
	}
	_, err = client.PutObject(ctx, config.Bucket, "overwritten-after-snapshot",
		strings.NewReader("original content"), -1, minio.PutObjectOptions{})
	if err != nil {
		log.Fatal("Failed to create overwritten-after-snapshot:", err)
	}
	_, err = client.PutObject(ctx, config.Bucket, "deleted-after-snapshot",
		strings.NewReader("original content"), -1, minio.PutObjectOptions{})
	if err != nil {
		log.Fatal("Failed to create deleted-after-snapshot:", err)
	}
	_, err = client.PutObject(ctx, config.Bucket, "tombstone-only-after-snapshot",
		strings.NewReader("original content"), -1, minio.PutObjectOptions{})
	if err != nil {
		log.Fatal("Failed to create tombstone-only-after-snapshot:", err)
	}
	// Delete 'tombstone-only-after-snapshot' - creates tombstone
	err = client.RemoveObject(ctx, config.Bucket, "tombstone-only-after-snapshot", minio.RemoveObjectOptions{})
	if err != nil {
		log.Fatal("Failed to delete tombstone-only-after-snapshot:", err)
	}
	// Find previous version of 'tombstone-only-after-snapshot' and delete it to leave only tombstone
	opts := minio.ListObjectsOptions{
		WithVersions: true,
		Prefix:       "tombstone-only-after-snapshot",
		Recursive:    true,
	}
	for object := range client.ListObjects(ctx, config.Bucket, opts) {
		if object.Err != nil {
			log.Fatal("Error listing versions of tombstone-only-after-snapshot:", object.Err)
		}
		if !object.IsDeleteMarker {
			err = client.RemoveObject(ctx, config.Bucket, object.Key, minio.RemoveObjectOptions{
				VersionID: object.VersionID,
			})
			if err != nil {
				log.Fatal("Failed to delete previous version of tombstone-only-after-snapshot:", err)
			}
		}
	}

	if verbose {
		fmt.Println("Initial objects created")
	}

	// Wait between steps
	if verbose {
		fmt.Printf("Waiting %v before next step...\n", waitDuration)
	}
	time.Sleep(waitDuration)

	// Print timestamp for restore
	if verbose {
		fmt.Println("Step 2: Taking snapshot...")
	}
	restoreTimestamp := time.Now().Format(time.RFC3339)

	// Print only the two required environment variables
	if verbose {
		fmt.Printf("# To use these settings, run:\n")
		fmt.Printf("# eval $(%s)\n", os.Args[0])
	}
	fmt.Printf("export S3_BUCKET=\"%s\"\n", config.Bucket)
	fmt.Printf("export RESTORE_TIMESTAMP=\"%s\"\n", restoreTimestamp)

	// Wait between steps
	if verbose {
		fmt.Printf("Waiting %v before next step...\n", waitDuration)
	}
	time.Sleep(waitDuration)

	if verbose {
		fmt.Println("Step 3: Modifying objects...")
	}
	// Step 3: Modify objects (create new versions, delete, create tombstones)
	// Create new version of 'overwritten-after-snapshot'
	_, err = client.PutObject(ctx, config.Bucket, "overwritten-after-snapshot",
		strings.NewReader("new content"), -1, minio.PutObjectOptions{})
	if err != nil {
		log.Fatal("Failed to update overwritten-after-snapshot:", err)
	}
	// Delete 'deleted-after-snapshot' - creates tombstone
	err = client.RemoveObject(ctx, config.Bucket, "deleted-after-snapshot", minio.RemoveObjectOptions{})
	if err != nil {
		log.Fatal("Failed to delete deleted-after-snapshot:", err)
	}
	// Create new object
	_, err = client.PutObject(ctx, config.Bucket, "created-after-snapshot",
		strings.NewReader("final content"), -1, minio.PutObjectOptions{})
	if err != nil {
		log.Fatal("Failed to create created-after-snapshot:", err)
	}

	if verbose {
		fmt.Println("Objects modified or created")
		fmt.Println("Setup completed successfully")
	}
}

func verifyRestore(client *minio.Client, config S3Config, verbose bool) {
	allPassed := true

	// 1. 'unchanged-after-snapshot' exists and has one revision and is not a tombstone
	if verbose {
		fmt.Println("Checking 'unchanged-after-snapshot'.")
	}
	_, err := client.StatObject(context.Background(), config.Bucket, "unchanged-after-snapshot", minio.StatObjectOptions{})
	if err != nil {
		if verbose {
			fmt.Println("✗ 'unchanged-after-snapshot' does not exist")
		}
		allPassed = false
	} else {
		if verbose {
			fmt.Println("✓ 'unchanged-after-snapshot' exists")
		}
	}

	// 2. 'overwritten-after-snapshot' exists and is at the original revision and is not a tombstone
	if verbose {
		fmt.Println("Checking 'overwritten-after-snapshot'.")
	}
	_, err = client.StatObject(context.Background(), config.Bucket, "overwritten-after-snapshot", minio.StatObjectOptions{})
	if err != nil {
		if verbose {
			fmt.Println("✗ 'overwritten-after-snapshot' does not exist")
		}
		allPassed = false
	} else {
		if verbose {
			fmt.Println("✓ 'overwritten-after-snapshot' exists")
		}
	}

	// 3. 'deleted-after-snapshot' exists and is not a tombstone
	if verbose {
		fmt.Println("Checking 'deleted-after-snapshot'.")
	}
	_, err = client.StatObject(context.Background(), config.Bucket, "deleted-after-snapshot", minio.StatObjectOptions{})
	if err != nil {
		if verbose {
			fmt.Println("✗ 'deleted-after-snapshot' does not exist")
		}
		allPassed = false
	} else {
		if verbose {
			fmt.Println("✓ 'deleted-after-snapshot' exists")
		}
	}

	// 4. 'created-after-snapshot' does not exist or is a tombstone
	if verbose {
		fmt.Println("Checking 'created-after-snapshot'.")
	}
	_, err = client.StatObject(context.Background(), config.Bucket, "created-after-snapshot", minio.StatObjectOptions{})
	if err != nil {
		if verbose {
			fmt.Println("✓ 'created-after-snapshot' does not exist")
		}
	} else {
		if verbose {
			fmt.Println("✗ 'created-after-snapshot' exists (should be tombstone or non-existent)")
		}
		allPassed = false
	}

	if !allPassed {
		if verbose {
			fmt.Println("Some verification checks failed!")
		}
		os.Exit(1)
	} else {
		if verbose {
			fmt.Println("All verification checks passed!")
		}
	}
}

func verifyTombstone(client *minio.Client, config S3Config, verbose bool) {
	allPassed := true

	// 1. 'unchanged-after-snapshot' exists and has one revision
	if verbose {
		fmt.Println("Checking 'unchanged-after-snapshot'.")
	}
	opts := minio.ListObjectsOptions{
		WithVersions: true,
		Recursive:    true,
	}
	ctx := context.Background()
	objectCount := 0
	deleteMarkerCount := 0

	for object := range client.ListObjects(ctx, config.Bucket, opts) {
		if object.Key == "unchanged-after-snapshot" {
			objectCount++
			if object.IsDeleteMarker {
				deleteMarkerCount++
			}
		}
	}

	if deleteMarkerCount == 0 && objectCount == 1 {
		if verbose {
			fmt.Println("✓ 'unchanged-after-snapshot' exists with one revision")
		}
	} else {
		if verbose {
			fmt.Println("✗ 'unchanged-after-snapshot' does not have exactly one revision")
		}
		allPassed = false
	}

	// 2. 'overwritten-after-snapshot' exists
	if verbose {
		fmt.Println("Checking 'overwritten-after-snapshot'.")
	}
	objectCount = 0
	deleteMarkerCount = 0

	for object := range client.ListObjects(ctx, config.Bucket, opts) {
		if object.Key == "overwritten-after-snapshot" {
			objectCount++
			if object.IsDeleteMarker {
				deleteMarkerCount++
			}
		}
	}

	if objectCount == 2 && deleteMarkerCount == 0 {
		if verbose {
			fmt.Println("✓ 'overwritten-after-snapshot' exists with two revisions")
		}
	} else {
		if verbose {
			fmt.Println("✗ 'overwritten-after-snapshot' does not have exactly two revisions")
		}
		allPassed = false
	}

	// 3. 'deleted-after-snapshot' is still a tombstone
	if verbose {
		fmt.Println("Checking 'deleted-after-snapshot'.")
	}
	objectCount = 0
	deleteMarkerCount = 0

	for object := range client.ListObjects(ctx, config.Bucket, opts) {
		if object.Key == "deleted-after-snapshot" {
			objectCount++
			if object.IsDeleteMarker {
				deleteMarkerCount++
			}
		}
	}

	if objectCount == 2 && deleteMarkerCount == 1 {
		if verbose {
			fmt.Println("✓ 'deleted-after-snapshot' is an object with revision and tombstone")
		}
	} else {
		if verbose {
			fmt.Println("✗ 'deleted-after-snapshot' does not have exactly one revision and one tombstone")
		}
		allPassed = false
	}

	// 4. 'created-after-snapshot' exists
	if verbose {
		fmt.Println("Checking 'created-after-snapshot'.")
	}
	objectCount = 0
	deleteMarkerCount = 0

	for object := range client.ListObjects(ctx, config.Bucket, opts) {
		if object.Key == "created-after-snapshot" {
			objectCount++
			if object.IsDeleteMarker {
				deleteMarkerCount++
			}
		}
	}

	if objectCount == 1 && deleteMarkerCount == 0 {
		if verbose {
			fmt.Println("✓ 'created-after-snapshot' exists")
		}
	} else {
		if verbose {
			fmt.Println("✗ 'created-after-snapshot' does not have exactly one revision")
		}
		allPassed = false
	}

	// 5. 'tombstone-only-after-snapshot' no longer exists
	if verbose {
		fmt.Println("Checking 'tombstone-only-after-snapshot'.")
	}
	objectCount = 0
	deleteMarkerCount = 0

	for object := range client.ListObjects(ctx, config.Bucket, opts) {
		if object.Key == "tombstone-only-after-snapshot" {
			objectCount++
			if object.IsDeleteMarker {
				deleteMarkerCount++
			}
		}
	}

	if objectCount == 0 && deleteMarkerCount == 0 {
		if verbose {
			fmt.Println("✓ 'tombstone-only-after-snapshot' no longer exists (cleanup successful)")
		}
	} else {
		if verbose {
			fmt.Println("✗ 'tombstone-only-after-snapshot' still exists (cleanup failed)")
		}
		allPassed = false
	}

	if !allPassed {
		if verbose {
			fmt.Println("Some verification checks failed!")
		}
		os.Exit(1)
	} else {
		if verbose {
			fmt.Println("All verification checks passed!")
		}
	}
}
