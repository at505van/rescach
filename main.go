package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"time"
)

const acceptJSON = "application/json"

const usageText = `rescach keeps JSON HTTP responses on disk with a TTL.

Usage:
  rescach --dir cache --ttl 10m fetch <url>
  rescach --dir cache --ttl 10m get <url>
  rescach --dir cache --ttl 10m list
  rescach --dir cache --ttl 10m evict
`

func main() {
	if err := run(os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func run(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("rescach", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dir := fs.String("dir", "cache", "directory that holds cached entries")
	ttlRaw := fs.String("ttl", "10m", "entry lifetime, e.g. 10m or 600")
	timeout := fs.Duration("timeout", 10*time.Second, "upstream request timeout")
	fs.Usage = func() { fmt.Fprint(stderr, usageText) }
	if err := fs.Parse(args); err != nil {
		return err
	}
	ttl, err := ParseTTL(*ttlRaw)
	if err != nil {
		return err
	}
	store, err := NewStore(*dir, ttl)
	if err != nil {
		return err
	}
	client := &http.Client{Timeout: *timeout}
	rest := fs.Args()
	if len(rest) == 0 {
		fs.Usage()
		return errors.New("missing command")
	}
	switch rest[0] {
	case "fetch":
		if len(rest) < 2 {
			return errors.New("fetch needs a url")
		}
		entry, err := fetchEntry(client, rest[1])
		if err != nil {
			return err
		}
		if err := store.Put(entry); err != nil {
			return err
		}
		fmt.Fprintf(stdout, "%s\t%d\t%s\n", entry.Key, entry.Status, entry.URL)
		return nil
	case "get":
		if len(rest) < 2 {
			return errors.New("get needs a url")
		}
		url := rest[1]
		key := RequestKey{Method: http.MethodGet, URL: url, Accept: acceptJSON}.Hash()
		if entry, err := store.Get(key, time.Now().UTC()); err == nil {
			fmt.Fprintln(stdout, entry.Body)
			return nil
		}
		entry, err := fetchEntry(client, url)
		if err != nil {
			return err
		}
		if err := store.Put(entry); err != nil {
			return err
		}
		fmt.Fprintln(stdout, entry.Body)
		return nil
	case "list":
		entries, err := store.List(time.Now().UTC())
		if err != nil {
			return err
		}
		for _, e := range entries {
			fmt.Fprintf(stdout, "%s\t%d\t%s\t%s\n", e.Key, e.Status, e.StoredAt.Format(time.RFC3339), e.URL)
		}
		return nil
	case "evict":
		removed, err := store.Evict(time.Now().UTC())
		if err != nil {
			return err
		}
		fmt.Fprintf(stdout, "removed %d entries\n", removed)
		return nil
	default:
		return fmt.Errorf("unknown command %q", rest[0])
	}
}

func fetchEntry(client *http.Client, url string) (Entry, error) {
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return Entry{}, fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("Accept", acceptJSON)
	resp, err := client.Do(req)
	if err != nil {
		return Entry{}, fmt.Errorf("fetch %s: %w", url, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return Entry{}, fmt.Errorf("read body: %w", err)
	}
	if !json.Valid(body) {
		return Entry{}, fmt.Errorf("%s did not return JSON", url)
	}
	key := RequestKey{Method: req.Method, URL: url, Accept: acceptJSON}.Hash()
	return Entry{
		Key:         key,
		Method:      req.Method,
		URL:         url,
		Status:      resp.StatusCode,
		ContentType: resp.Header.Get("Content-Type"),
		Body:        string(body),
		StoredAt:    time.Now().UTC(),
	}, nil
}
