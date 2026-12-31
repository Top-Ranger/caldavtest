package groups

import (
	"context"
	"fmt"
	"net/http"

	"caldavtest/internal/client"
	"caldavtest/internal/harness"
)

func strictRedirectApplyForbidden(t *harness.T, label string, response *client.Response) error {
	strictNoteStatus(t, label, response)
	if response.Status != http.StatusForbidden {
		t.Errorf("%s returned HTTP %d, want 403", label, response.Status)
		return fmt.Errorf("%s returned HTTP %d", label, response.Status)
	}
	return nil
}

func strictRedirectApplyState(ctx context.Context, t *harness.T, reference, target, label string) error {
	state, err := strictRedirectReadState(ctx, t, reference, label+" reference")
	if err != nil {
		return err
	}
	if err := strictRedirectExpectState(t, label+" reference", state, "target.txt", "temporary"); err != nil {
		return err
	}
	return strictRedirectExpectContent(ctx, t, target, "apply-target\n", label+" target")
}

func strictRedirectApplyRun(ctx context.Context, t *harness.T) error {
	label := "19g.7a direct Apply-T"
	parent := davCol(t, "strict-redirect-apply")
	if err := strictRedirectMKCOL(ctx, t, parent); err != nil {
		return err
	}
	target := parent + "/target.txt"
	control := parent + "/control.txt"
	if err := strictRedirectPut(ctx, t, target, "apply-target\n"); err != nil {
		return err
	}
	if err := strictRedirectPut(ctx, t, control, "control-before\n"); err != nil {
		return err
	}
	reference := parent + "/ref"
	created, err := strictRedirectCreate(ctx, t, reference, "target.txt", "temporary", label+" setup", false)
	if err != nil {
		return err
	}
	if !created {
		return harness.NotApplicablef("%s setup did not create a redirect reference", label)
	}
	if err := strictRedirectApplyState(ctx, t, reference, target, label+" baseline"); err != nil {
		return err
	}
	response, err := t.Fixtures.RequestNoRedirect(ctx, "GET", reference, nil, nil)
	if err != nil {
		return err
	}
	if !strictRedirectExpectResponse(t, label+" default GET control", response, http.StatusFound, reference, reference, "target.txt") {
		return fmt.Errorf("%s default GET control differs", label)
	}
	response, err = t.Fixtures.RequestNoRedirect(ctx, "GET", target, nil, map[string]string{"Apply-To-Redirect-Ref": "T"})
	if err != nil {
		return err
	}
	strictNoteStatus(t, label+" ordinary GET control", response)
	if response.Status != http.StatusOK || string(response.Body) != "apply-target\n" {
		t.Errorf("%s ordinary GET control returned HTTP %d/%q", label, response.Status, response.Body)
		return fmt.Errorf("%s ordinary GET control differs", label)
	}
	response, err = t.Fixtures.RequestNoRedirect(ctx, "GET", reference, nil, map[string]string{"Apply-To-Redirect-Ref": "T"})
	if err != nil {
		return err
	}
	if err := strictRedirectApplyForbidden(t, label+" GET", response); err != nil {
		return err
	}
	if err := strictRedirectApplyState(ctx, t, reference, target, label+" after GET"); err != nil {
		return err
	}
	response, err = t.Fixtures.RequestNoRedirect(ctx, "PUT", reference, []byte("replacement\n"), map[string]string{"Apply-To-Redirect-Ref": "T", "Content-Type": "text/plain; charset=utf-8"})
	if err != nil {
		return err
	}
	if err := strictRedirectApplyForbidden(t, label+" PUT", response); err != nil {
		return err
	}
	if err := strictRedirectApplyState(ctx, t, reference, target, label+" after PUT"); err != nil {
		return err
	}
	response, err = t.Fixtures.RequestNoRedirect(ctx, "GET", reference, nil, map[string]string{"Apply-To-Redirect-Ref": "T"})
	if err != nil {
		return err
	}
	if err := strictRedirectApplyForbidden(t, label+" GET after PUT", response); err != nil {
		return err
	}
	if err := strictRedirectApplyState(ctx, t, reference, target, label+" after repeated GET"); err != nil {
		return err
	}
	response, err = t.Fixtures.RequestNoRedirect(ctx, "PUT", control, []byte("control-after\n"), map[string]string{"Apply-To-Redirect-Ref": "T", "Content-Type": "text/plain; charset=utf-8"})
	if err != nil {
		return err
	}
	strictNoteStatus(t, label+" ordinary PUT control", response)
	if response.Status != http.StatusOK && response.Status != http.StatusNoContent {
		t.Errorf("%s ordinary PUT control returned HTTP %d, want 200 or 204", label, response.Status)
		return fmt.Errorf("%s ordinary PUT control returned HTTP %d", label, response.Status)
	}
	return strictRedirectExpectContent(ctx, t, control, "control-after\n", label+" ordinary PUT control")
}
