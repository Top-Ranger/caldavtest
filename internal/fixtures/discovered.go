package fixtures

import (
	"context"
	"fmt"
	"net/url"
	pathpkg "path"
	"sort"
	"strings"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
)

type Target struct {
	Client   *client.Client
	Prefixes []string
}

type discoveredMember struct {
	collection bool
}

type discoveredTarget struct {
	client   *client.Client
	prefixes []string
	roots    []string
	baseline map[string]bool
}

type DiscoveredCleanup struct {
	targets []discoveredTarget
}

type discoveredQueueItem struct {
	path  string
	depth int
}

func discoveredCanonicalPath(value string) string {
	return pathpkg.Clean(normalizePath(value))
}

func discoveredPrefixes(values []string) []string {
	seen := map[string]bool{}
	var prefixes []string
	for _, value := range values {
		if strings.TrimSpace(value) == "" {
			continue
		}
		path := discoveredCanonicalPath(value)
		if !seen[path] {
			seen[path] = true
			prefixes = append(prefixes, path)
		}
	}
	return prefixes
}

func discoveredWithin(path string, prefixes []string) bool {
	for _, prefix := range prefixes {
		if prefix == "/" || path == prefix || strings.HasPrefix(path, strings.TrimSuffix(prefix, "/")+"/") {
			return true
		}
	}
	return false
}

func discoveredResponsePath(cl *client.Client, response *client.Response, href string) (string, error) {
	root, err := url.Parse(cl.Root())
	if err != nil {
		return "", err
	}
	base := root
	if response != nil && response.URL != nil {
		base = response.URL
	}
	reference, err := url.Parse(strings.TrimSpace(href))
	if err != nil {
		return "", err
	}
	target := base.ResolveReference(reference)
	if target.Scheme != root.Scheme || target.Host != root.Host || target.Scheme != "http" && target.Scheme != "https" || target.User != nil || target.RawQuery != "" || target.Fragment != "" {
		return "", fmt.Errorf("cross-origin or unsupported discovered href %q", href)
	}
	path := target.EscapedPath()
	if path == "" {
		return "", fmt.Errorf("empty discovered href %q", href)
	}
	return discoveredCanonicalPath(path), nil
}

func discoveredScanCollection(ctx context.Context, cl *client.Client, path string, prefixes []string) (map[string]discoveredMember, error) {
	response, err := cl.Do(ctx, client.Request{
		Method: "PROPFIND", Path: path, Body: dav.PropfindBody(false, "<D:resourcetype/>"),
		Headers: map[string]string{"Depth": "1", "Content-Type": "application/xml; charset=utf-8"}, NoRedirect: true,
	})
	if err != nil {
		return nil, err
	}
	if response.Status != 207 {
		return nil, fmt.Errorf("PROPFIND %s returned HTTP %d", path, response.Status)
	}
	multistatus, err := dav.ParseMultistatus(response.Body)
	if err != nil {
		return nil, err
	}
	members := map[string]discoveredMember{}
	for _, item := range multistatus.Responses {
		if item.Status != "" {
			code, statusErr := dav.StatusCode(item.Status)
			if statusErr != nil || code < 200 || code >= 300 {
				continue
			}
		}
		memberPath, err := discoveredResponsePath(cl, response, item.Href)
		if err != nil {
			return nil, err
		}
		if !discoveredWithin(memberPath, prefixes) {
			return nil, fmt.Errorf("discovered href %q is outside the configured prefixes", item.Href)
		}
		if memberPath == discoveredCanonicalPath(path) {
			continue
		}
		collection := false
		if prop := item.Prop(); prop != nil {
			collection = prop.HasResourcetype("collection")
		}
		members[memberPath] = discoveredMember{collection: collection}
	}
	return members, nil
}

func NewDiscoveredCleanup(ctx context.Context, targets []Target) *DiscoveredCleanup {
	cleanup := &DiscoveredCleanup{}
	for _, target := range targets {
		if target.Client == nil {
			continue
		}
		current := discoveredTarget{client: target.Client, prefixes: discoveredPrefixes(target.Prefixes), baseline: map[string]bool{}}
		queue := make([]discoveredQueueItem, 0, len(current.prefixes))
		for _, prefix := range current.prefixes {
			queue = append(queue, discoveredQueueItem{path: prefix})
		}
		seen := map[string]bool{}
		for len(queue) > 0 {
			item := queue[0]
			queue = queue[1:]
			if seen[item.path] {
				continue
			}
			seen[item.path] = true
			members, err := discoveredScanCollection(ctx, current.client, item.path, current.prefixes)
			if err != nil {
				continue
			}
			current.roots = append(current.roots, item.path)
			current.baseline[item.path] = true
			for path, member := range members {
				current.baseline[path] = true
				if member.collection && item.depth < 1 {
					queue = append(queue, discoveredQueueItem{path: path, depth: item.depth + 1})
				}
			}
		}
		if len(current.roots) != 0 {
			cleanup.targets = append(cleanup.targets, current)
		}
	}
	return cleanup
}

func discoveredDelete(ctx context.Context, cl *client.Client, path string) error {
	response, err := cl.Do(ctx, client.Request{Method: "DELETE", Path: path, NoRedirect: true, Headers: map[string]string{"Apply-To-Redirect-Ref": "T"}})
	if err != nil {
		return err
	}
	if response.Status == 404 {
		return nil
	}
	if response.Status < 200 || response.Status >= 300 {
		return fmt.Errorf("DELETE returned HTTP %d", response.Status)
	}
	check, getErr := cl.Do(ctx, client.Request{Method: "GET", Path: path, NoRedirect: true, Headers: map[string]string{"Apply-To-Redirect-Ref": "T"}})
	if getErr == nil && check.Status == 404 {
		return nil
	}
	propfind, propfindErr := cl.Do(ctx, client.Request{Method: "PROPFIND", Path: path, Body: dav.PropfindBody(false, "<D:resourcetype/>"), Headers: map[string]string{"Depth": "0"}, NoRedirect: true})
	if propfindErr == nil && propfind.Status == 404 {
		return nil
	}
	if getErr != nil || propfindErr != nil {
		return fmt.Errorf("verify deletion: GET %v, PROPFIND %v", getErr, propfindErr)
	}
	return fmt.Errorf("verify deletion: GET status %d, PROPFIND status %d, want 404", check.Status, propfind.Status)
}

func (d *DiscoveredCleanup) Cleanup(ctx context.Context) []error {
	if d == nil {
		return nil
	}
	var errs []error
	for _, target := range d.targets {
		after := map[string]bool{}
		for _, root := range target.roots {
			members, err := discoveredScanCollection(ctx, target.client, root, target.prefixes)
			if err != nil {
				errs = append(errs, fmt.Errorf("discovered cleanup scan %s: %w", root, err))
				continue
			}
			after[root] = true
			for path := range members {
				after[path] = true
			}
		}
		var created []string
		for path := range after {
			if !target.baseline[path] && discoveredWithin(path, target.prefixes) {
				created = append(created, path)
			}
		}
		sort.Slice(created, func(i, j int) bool {
			left := strings.Count(created[i], "/")
			right := strings.Count(created[j], "/")
			if left != right {
				return left > right
			}
			return created[i] > created[j]
		})
		for _, path := range created {
			if err := discoveredDelete(ctx, target.client, path); err != nil {
				errs = append(errs, fmt.Errorf("discovered cleanup %s: %w", path, err))
			}
		}
	}
	return errs
}
