package groups

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"caldavtest/internal/harness"
)

func strictVersionGraphRefusalStatus(err error) int {
	var responseError *strictVersionGraphHTTPError
	if !errors.As(err, &responseError) {
		return 0
	}
	if responseError.status >= 400 && responseError.status < 500 || responseError.status == http.StatusNotImplemented {
		return responseError.status
	}
	return 0
}

func strictVersionGraphRefusal(err error) bool {
	return strictVersionGraphRefusalStatus(err) != 0
}

func strictVersionGraphBranchUnavailable(t *harness.T, format string, args ...any) (bool, error) {
	t.Notef("19c.12 branching history unavailable: "+format, args...)
	return false, nil
}

func strictVersionGraphBranch(ctx context.Context, t *harness.T, state *strictVersionGraphState) (bool, error) {
	simple := strictVersionGraphNewExpectation(state, "branch setup simple baseline", false, []string{})
	beforeCheckout, err := strictVersionGraphCapture(ctx, t, state, simple)
	if err != nil {
		return false, err
	}
	_, err = strictVersionGraphMethod(ctx, t, state.target, "CHECKOUT", "19c.12 branch CHECKOUT", "checkout-response", nil, http.StatusOK, http.StatusNoContent)
	if err != nil {
		if !strictVersionGraphRefusal(err) {
			return false, err
		}
		if verifyErr := strictVersionGraphVerifyUnchanged(ctx, t, state, simple, beforeCheckout, "19c.12 refused branch CHECKOUT"); verifyErr != nil {
			return false, verifyErr
		}
		return strictVersionGraphBranchUnavailable(t, "CHECKOUT returned HTTP %d with no state change", strictVersionGraphRefusalStatus(err))
	}
	current := state.versions[len(state.versions)-1]
	checkedOut := strictVersionGraphNewExpectation(state, "branch CHECKOUT", true, []string{current})
	beforePatch, err := strictVersionGraphCapture(ctx, t, state, checkedOut)
	if err != nil {
		return false, err
	}
	if err := strictVersionGraphRunTree(ctx, t, state, checkedOut, beforePatch, state.target, "19c.12 checked-out controlled version-tree"); err != nil {
		return false, err
	}
	body := strictWrongStatePredecessorProperty(simple.root)
	response, err := t.Fixtures.RequestNoRedirect(ctx, "PROPPATCH", strings.TrimPrefix(state.target, "/"), body, map[string]string{"Content-Type": "application/xml; charset=utf-8"})
	if err != nil {
		return false, err
	}
	strictNoteStatus(t, "19c.12 branch predecessor-set PROPPATCH", response)
	key := strictWrongStatePropertyKey{space: davNamespace, local: "predecessor-set"}
	refused, err := strictWrongStatePatchRefusal(response, state.target, key, t.Client)
	if err != nil {
		return false, err
	}
	if refused {
		if err := strictVersionGraphVerifyUnchanged(ctx, t, state, checkedOut, beforePatch, "19c.12 refused branch predecessor-set"); err != nil {
			return false, err
		}
		return strictVersionGraphBranchUnavailable(t, "predecessor-set modification was refused with HTTP %d and no state change", response.Status)
	}
	if err := strictWrongStatePatchSuccess(response, state.target, key, t.Client); err != nil {
		return false, err
	}
	changedPredecessor := strictVersionGraphNewExpectation(state, "branch predecessor-set", true, []string{simple.root})
	beforeCheckin, err := strictVersionGraphCapture(ctx, t, state, changedPredecessor)
	if err != nil {
		return false, err
	}
	checkinBody := []byte(`<?xml version="1.0" encoding="utf-8"?><D:checkin xmlns:D="DAV:"><D:fork-ok/></D:checkin>`)
	checkin, err := strictVersionGraphMethod(ctx, t, state.target, "CHECKIN", "19c.12 branch CHECKIN", "checkin-response", checkinBody, http.StatusOK, http.StatusCreated)
	if err != nil {
		if !strictVersionGraphRefusal(err) {
			return false, err
		}
		if verifyErr := strictVersionGraphVerifyUnchanged(ctx, t, state, changedPredecessor, beforeCheckin, "19c.12 refused branch CHECKIN"); verifyErr != nil {
			return false, verifyErr
		}
		return strictVersionGraphBranchUnavailable(t, "forking CHECKIN returned HTTP %d with no state change", strictVersionGraphRefusalStatus(err))
	}
	newPath, err := strictVersionGraphLocation(t, state, checkin)
	if err != nil {
		if strictACEvaluationIsSkip(err) {
			return strictVersionGraphBranchUnavailable(t, "%v", err)
		}
		return false, err
	}
	state.versions = append(state.versions, newPath)
	return true, nil
}
