package groups

import (
	"bytes"
	"context"
	"fmt"
	"math/big"
	"net/http"

	"caldavtest/internal/discovery"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

type strictQuotaAccountingSnapshot struct {
	used      *big.Int
	available *big.Int
}

func strictQuotaAccountingRead(ctx context.Context, t *harness.T, col, label string) (strictQuotaAccountingSnapshot, error) {
	var zero strictQuotaAccountingSnapshot
	response, err := strictQuotaProps(ctx, t, col)
	if err != nil {
		return zero, err
	}
	used, ok := strictQuotaValue(t, label+" quota-used-bytes", response, "quota-used-bytes", true)
	if !ok {
		return zero, fmt.Errorf("%s: invalid required quota-used-bytes", label)
	}
	available, availableOK := strictQuotaValue(t, label+" quota-available-bytes", response, "quota-available-bytes", false)
	if !availableOK && strictPropstat(response, davNamespace, "quota-available-bytes", 404) == nil {
		return zero, fmt.Errorf("%s: invalid quota-available-bytes", label)
	}
	snapshot := strictQuotaAccountingSnapshot{used: used}
	if availableOK {
		snapshot.available = available
	}
	return snapshot, nil
}

func strictQuotaAccountingEqual(left, right strictQuotaAccountingSnapshot) bool {
	if left.used.Cmp(right.used) != 0 || (left.available == nil) != (right.available == nil) {
		return false
	}
	return left.available == nil || left.available.Cmp(right.available) == 0
}

func strictQuotaAccountingRepeat(ctx context.Context, t *harness.T, col, label string) (strictQuotaAccountingSnapshot, error) {
	first, err := strictQuotaAccountingRead(ctx, t, col, label+" first read")
	if err != nil {
		return strictQuotaAccountingSnapshot{}, err
	}
	second, err := strictQuotaAccountingRead(ctx, t, col, label+" repeated read")
	if err != nil {
		return strictQuotaAccountingSnapshot{}, err
	}
	if !strictQuotaAccountingEqual(first, second) {
		t.Notef("SHOULD: %s quota values changed between repeated reads", label)
	}
	return second, nil
}

func strictQuotaAccountingBodySize(snapshot strictQuotaAccountingSnapshot) (int, bool) {
	const maximum = 4096
	size := maximum
	if snapshot.available != nil && snapshot.available.IsUint64() {
		available := snapshot.available.Uint64()
		if available < 256 {
			return 0, false
		}
		if available/4 < uint64(size) {
			size = int(available / 4)
		}
	}
	if size < 64 {
		size = 64
	}
	return size, true
}

func strictQuotaAccountingBody(size int, seed byte) []byte {
	body := make([]byte, size)
	for index := range body {
		body[index] = seed + byte(index%251)
	}
	return body
}

func strictQuotaAccountingPut(ctx context.Context, t *harness.T, path string, body []byte) (int, error) {
	response, err := t.Fixtures.Request(ctx, http.MethodPut, path, body, map[string]string{"Content-Type": "application/octet-stream"})
	if err != nil {
		return 0, err
	}
	strictNoteStatus(t, "19g.1 control PUT "+path, response)
	if response.Status >= 200 && response.Status < 300 {
		t.Fixtures.Track(path)
		return response.Status, nil
	}
	switch response.Status {
	case http.StatusBadRequest, http.StatusForbidden, http.StatusMethodNotAllowed, http.StatusConflict, http.StatusRequestEntityTooLarge, http.StatusUnsupportedMediaType, http.StatusInsufficientStorage:
		return response.Status, fmt.Errorf("quota control PUT %s returned HTTP %d: %w", path, response.Status, fixtures.ErrUnsupported)
	default:
		return response.Status, fmt.Errorf("quota control PUT %s returned HTTP %d", path, response.Status)
	}
}

func strictQuotaAccountingNote(t *harness.T, label string, status int, before, after strictQuotaAccountingSnapshot) {
	usedDelta := new(big.Int).Sub(after.used, before.used)
	availableDelta := "unreported"
	if before.available != nil && after.available != nil {
		availableDelta = new(big.Int).Sub(after.available, before.available).String()
	} else if (before.available == nil) != (after.available == nil) {
		availableDelta = "presence-changed"
	}
	t.Notef("19g.1 %s status=%d used-delta=%s available-delta=%s", label, status, usedDelta.String(), availableDelta)
}

func strictQuotaAccountingCheck(t *harness.T, label, operation string, before, after strictQuotaAccountingSnapshot) error {
	if before.available != nil {
		allocation := new(big.Int).Add(before.used, before.available)
		if after.used.Cmp(allocation) > 0 {
			t.Errorf("%s: quota used %s exceeds previous allocation %s", label, after.used, allocation)
			return fmt.Errorf("%s: quota allocation exceeded", label)
		}
	}
	switch operation {
	case "PUT create":
		if after.used.Cmp(before.used) < 0 {
			t.Errorf("%s: quota used decreased from %s to %s after create", label, before.used, after.used)
			return fmt.Errorf("%s: create decreased quota usage", label)
		}
	case "DELETE":
		if after.used.Cmp(before.used) > 0 {
			t.Errorf("%s: quota used increased from %s to %s after DELETE", label, before.used, after.used)
			return fmt.Errorf("%s: DELETE increased quota usage", label)
		}
	}
	return nil
}

func strictQuotaAccountingExpectBody(ctx context.Context, t *harness.T, path string, want []byte) error {
	response, err := t.Fixtures.GET(ctx, path)
	if err != nil {
		return err
	}
	if response.Status != http.StatusOK || !bytes.Equal(response.Body, want) {
		t.Errorf("19g.1 GET %s returned status %d or different content", path, response.Status)
		return fmt.Errorf("19g.1 stored representation mismatch for %s", path)
	}
	return nil
}

func strictQuotaAccountingRun(ctx context.Context, t *harness.T) error {
	col := davCol(t, "strict-quota-accounting")
	if err := t.Fixtures.MKCOL(ctx, col); err != nil {
		return err
	}
	initial, err := strictQuotaAccountingRepeat(ctx, t, col, "initial")
	if err != nil {
		return err
	}
	size, ok := strictQuotaAccountingBodySize(initial)
	if !ok {
		return harness.NotApplicablef("19g.1 advertised quota is too small for bounded accounting fixtures")
	}
	obj := col + "/object.bin"
	createBody := strictQuotaAccountingBody(size, 1)
	status, err := strictQuotaAccountingPut(ctx, t, obj, createBody)
	if err != nil {
		return err
	}
	afterCreate, err := strictQuotaAccountingRepeat(ctx, t, col, "after PUT create")
	if err != nil {
		return err
	}
	strictQuotaAccountingNote(t, "PUT create", status, initial, afterCreate)
	if err := strictQuotaAccountingCheck(t, "PUT create", "PUT create", initial, afterCreate); err != nil {
		return err
	}
	if err := strictQuotaAccountingExpectBody(ctx, t, obj, createBody); err != nil {
		return err
	}
	overwriteBody := strictQuotaAccountingBody(size/2, 2)
	status, err = strictQuotaAccountingPut(ctx, t, obj, overwriteBody)
	if err != nil {
		return err
	}
	afterOverwrite, err := strictQuotaAccountingRepeat(ctx, t, col, "after PUT overwrite")
	if err != nil {
		return err
	}
	strictQuotaAccountingNote(t, "PUT overwrite", status, afterCreate, afterOverwrite)
	if err := strictQuotaAccountingCheck(t, "PUT overwrite", "PUT overwrite", afterCreate, afterOverwrite); err != nil {
		return err
	}
	if err := strictQuotaAccountingExpectBody(ctx, t, obj, overwriteBody); err != nil {
		return err
	}
	response, err := t.Fixtures.Request(ctx, http.MethodDelete, obj, nil, nil)
	if err != nil {
		return err
	}
	strictNoteStatus(t, "19g.1 control DELETE "+obj, response)
	if response.Status < 200 || response.Status >= 300 {
		return fmt.Errorf("19g.1 control DELETE %s returned HTTP %d", obj, response.Status)
	}
	afterDelete, err := strictQuotaAccountingRepeat(ctx, t, col, "after DELETE")
	if err != nil {
		return err
	}
	strictQuotaAccountingNote(t, "DELETE", response.Status, afterOverwrite, afterDelete)
	if err := strictQuotaAccountingCheck(t, "DELETE", "DELETE", afterOverwrite, afterDelete); err != nil {
		return err
	}
	deleted, err := t.Fixtures.GET(ctx, obj)
	if err != nil {
		return err
	}
	if deleted.Status != http.StatusNotFound {
		t.Errorf("19g.1 GET deleted object returned HTTP %d, want 404", deleted.Status)
		return fmt.Errorf("19g.1 deleted object remains visible")
	}
	return nil
}

func registerStrictQuota(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "strict-quota",
		Cases: []harness.Case{
			{
				ID: "19g.1-quota-accounting", Group: "strict-quota", Kind: harness.Positive,
				Requires: []string{"quota"}, RequiresFunc: func(features *discovery.Features) bool { return features.HasQuota },
				Run: strictQuotaAccountingRun,
			},
		},
	})
}
