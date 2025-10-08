package main

import (
	"context"
	"flag"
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
	Bucket   string
	UseSSL   bool
}

func main() {
	if len(os.Args) < 2 {
		fmt.Println("Usage: s3ctl <command> [options]")
		fmt.Println("Commands:")
		fmt.Println("  restore              Restore bucket to a given timestamp (requires RESTORE_TIMESTAMP env var)")
		fmt.Println("  cleanup-tombstones   Delete stale delete markers (tombstones) with no live versions")
		os.Exit(1)
	}

	cmd := os.Args[1]
	cfg := loadConfigFromEnv()

	ctx := context.Background()
	client, err := minio.New(cfg.Endpoint, &minio.Options{
		Creds:  credentials.NewStaticV4(cfg.Access, cfg.Secret, ""),
		Secure: cfg.UseSSL,
	})
	if err != nil {
		log.Fatalf("Failed to initialize S3 client: %v", err)
	}

	switch cmd {
	case "restore":
		restoreCmd(ctx, client, cfg, os.Args[2:])
	case "cleanup-tombstones":
		cleanupTombstonesCmd(ctx, client, cfg, os.Args[2:])
	default:
		log.Fatalf("Unknown command: %s", cmd)
	}
}

func loadConfigFromEnv() S3Config {
	endpoint := os.Getenv("S3_ENDPOINT")
	access := os.Getenv("S3_ACCESS_KEY")
	secret := os.Getenv("S3_SECRET_KEY")
	bucket := os.Getenv("S3_BUCKET")
	useSSLStr := os.Getenv("S3_USE_SSL")

	if endpoint == "" || access == "" || secret == "" || bucket == "" {
		log.Fatal("Missing one or more required environment variables: S3_ENDPOINT, S3_ACCESS_KEY, S3_SECRET_KEY, S3_BUCKET")
	}

	useSSL, err := strconv.ParseBool(useSSLStr)
	if err != nil {
		useSSL = false
	}

	return S3Config{
		Endpoint: endpoint,
		Access:   access,
		Secret:   secret,
		Bucket:   bucket,
		UseSSL:   useSSL,
	}
}

func restoreCmd(ctx context.Context, client *minio.Client, cfg S3Config, args []string) {
	flags := flag.NewFlagSet("restore", flag.ExitOnError)
	dryRun := flags.Bool("dry-run", true, "Only show what would be restored")
	flags.Parse(args)

	restoreTimestamp := os.Getenv("RESTORE_TIMESTAMP")
	if restoreTimestamp == "" {
		log.Fatal("RESTORE_TIMESTAMP environment variable is required for the restore command")
	}

	restoreTime, err := time.Parse(time.RFC3339, restoreTimestamp)
	if err != nil {
		log.Fatalf("Invalid RESTORE_TIMESTAMP: %v", err)
	}

	fmt.Printf("Restoring bucket %s to state at %s (dry-run=%v)\n",
		cfg.Bucket, restoreTime.Format(time.RFC3339), *dryRun)

	opts := minio.ListObjectsOptions{
		WithVersions: true,
		Recursive:    true,
	}

	for object := range client.ListObjects(ctx, cfg.Bucket, opts) {
		if object.Err != nil {
			log.Printf("Error listing object: %v", object.Err)
			continue
		}

		// Undelete if this is a delete marker newer than restoreTime
		if object.IsDeleteMarker && object.LastModified.After(restoreTime) {
			fmt.Printf("Undeleting: %s (delete marker version %s)\n", object.Key, object.VersionID)
			if !*dryRun {
				err := client.RemoveObject(ctx, cfg.Bucket, object.Key, minio.RemoveObjectOptions{
					VersionID: object.VersionID,
				})
				if err != nil {
					log.Printf("Failed to undelete %s: %v", object.Key, err)
				}
			}
			continue
		}

		// Restore archived objects
		if isArchiveClass(object.StorageClass) && object.LastModified.Before(restoreTime) {
			fmt.Printf("Restoring archived object: %s (version %s)\n", object.Key, object.VersionID)
			if !*dryRun {
				days := 3
				tier := minio.TierStandard // or minio.TierExpedited / minio.TierBulk

				req := minio.RestoreRequest{
					Days: &days,
					Tier: &tier,
				}
				err := client.RestoreObject(ctx, cfg.Bucket, object.Key, object.VersionID, req)
				if err != nil {
					log.Printf("Failed to restore object %s: %v", object.Key, err)
				}
			}
		}
	}

	fmt.Println("Restore process completed.")
}

func cleanupTombstonesCmd(ctx context.Context, client *minio.Client, cfg S3Config, args []string) {
	flags := flag.NewFlagSet("cleanup-tombstones", flag.ExitOnError)
	dryRun := flags.Bool("dry-run", true, "Only show what would be deleted")
	flags.Parse(args)

	fmt.Printf("Scanning bucket %s for stale delete markers (dry-run=%v)...\n", cfg.Bucket, *dryRun)

	opts := minio.ListObjectsOptions{
		WithVersions: true,
		Recursive:    true,
	}

	type objState struct {
		hasLiveVersion bool
		deleteMarkers  []minio.ObjectInfo
	}

	state := make(map[string]*objState)

	for object := range client.ListObjects(ctx, cfg.Bucket, opts) {
		if object.Err != nil {
			log.Printf("Error listing object: %v", object.Err)
			continue
		}

		s, ok := state[object.Key]
		if !ok {
			s = &objState{}
			state[object.Key] = s
		}

		if object.IsDeleteMarker {
			s.deleteMarkers = append(s.deleteMarkers, object)
		} else {
			s.hasLiveVersion = true
		}
	}

	for key, st := range state {
		if !st.hasLiveVersion && len(st.deleteMarkers) > 0 {
			for _, marker := range st.deleteMarkers {
				fmt.Printf("Deleting stale tombstone: %s (version %s)\n", key, marker.VersionID)
				if !*dryRun {
					err := client.RemoveObject(ctx, cfg.Bucket, key, minio.RemoveObjectOptions{
						VersionID: marker.VersionID,
					})
					if err != nil {
						log.Printf("Failed to delete tombstone %s: %v", key, err)
					}
				}
			}
		}
	}

	fmt.Println("Tombstone cleanup completed.")
}

func isArchiveClass(storageClass string) bool {
	switch storageClass {
	case "GLACIER", "DEEP_ARCHIVE", "ARCHIVE":
		return true
	default:
		return false
	}
}
