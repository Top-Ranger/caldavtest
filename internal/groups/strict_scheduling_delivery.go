package groups

import (
	"context"
	"fmt"
	"reflect"
	"time"

	"caldavtest/internal/client"
	"caldavtest/internal/harness"
)

type strictSchedulingDeliveryDirectPrivileges struct {
	grant map[strictACEvaluationKey]bool
	deny  map[strictACEvaluationKey]bool
}

type strictSchedulingDeliveryACL struct {
	owner            *strictSchedulingDenialEndpoint
	grantee          *strictSchedulingDenialEndpoint
	path             string
	baseline         *strictACEvaluationResource
	baselineCurrent  map[strictACEvaluationKey]bool
	baselineReadable bool
	baselineDirect   strictSchedulingDeliveryDirectPrivileges
	active           bool
}

func strictSchedulingDeliveryPrivileges() []strictACEvaluationKey {
	return []strictACEvaluationKey{
		strictSchedulingDenialDAVKey("read"),
		strictSchedulingDenialDAVKey("read-current-user-privilege-set"),
		strictSchedulingDenialKey("schedule-deliver"),
	}
}

func strictSchedulingDeliveryRequiredCurrent() []strictACEvaluationKey {
	return []strictACEvaluationKey{
		strictSchedulingDenialDAVKey("read"),
		strictSchedulingDenialDAVKey("read-current-user-privilege-set"),
		strictSchedulingDenialKey("schedule-deliver-invite"),
		strictSchedulingDenialKey("schedule-deliver-reply"),
		strictSchedulingDenialKey("schedule-query-freebusy"),
	}
}

func strictSchedulingDeliveryDiscover(ctx context.Context, cl *client.Client, label string) (*strictSchedulingDenialEndpoint, error) {
	response, root, err := strictEntryPointPropfind(ctx, cl, "/", "0", "<D:current-user-principal/>")
	if err != nil {
		return nil, err
	}
	target, err := strictEntryPointSingleResponse(root, "/")
	if err != nil {
		return nil, err
	}
	principal, err := strictEntryPointPropertyHref(cl, response, target, davNamespace, "current-user-principal", true)
	if err != nil {
		return nil, err
	}
	response, root, err = strictEntryPointPropfind(ctx, cl, principal, "0", `<C:schedule-inbox-URL xmlns:C="urn:ietf:params:xml:ns:caldav"/>`)
	if err != nil {
		return nil, err
	}
	target, err = strictEntryPointSingleResponse(root, principal)
	if err != nil {
		return nil, err
	}
	inbox, err := strictEntryPointPropertyHref(cl, response, target, caldavNamespace, "schedule-inbox-URL", true)
	if err != nil {
		return nil, err
	}
	if inbox == "" {
		return nil, fmt.Errorf("%s principal has an empty scheduling Inbox", label)
	}
	return &strictSchedulingDenialEndpoint{client: cl, principal: principal, inbox: inbox}, nil
}

func strictSchedulingDeliveryMatchACE(cl *client.Client, resource *strictACEvaluationResource, ace strictACEvaluationACE, grantee *strictSchedulingDenialEndpoint) (bool, error) {
	if ace.invert || ace.principal == nil || len(ace.principal.Children) != 1 {
		return false, nil
	}
	choice := ace.principal.Children[0]
	if choice.Name.Space != davNamespace || choice.Name.Local != "href" {
		return false, nil
	}
	resolved, err := strictPrincipalSearchResolveResource(cl, resource.path, strictXMLText(choice))
	if err != nil {
		return false, err
	}
	return strictPrincipalMatchPath(resolved) == strictPrincipalMatchPath(grantee.principal), nil
}

func strictSchedulingDeliveryDirectState(cl *client.Client, resource *strictACEvaluationResource, grantee *strictSchedulingDenialEndpoint) (strictSchedulingDeliveryDirectPrivileges, error) {
	state := strictSchedulingDeliveryDirectPrivileges{grant: map[strictACEvaluationKey]bool{}, deny: map[strictACEvaluationKey]bool{}}
	for _, ace := range resource.aces {
		matched, err := strictSchedulingDeliveryMatchACE(cl, resource, ace, grantee)
		if err != nil {
			return state, err
		}
		if !matched {
			continue
		}
		destination := state.grant
		if !ace.grant {
			destination = state.deny
		}
		for _, key := range ace.privileges {
			entry := resource.tree.nodes[key]
			if entry == nil {
				return state, fmt.Errorf("ACE uses unsupported privilege %s", strictACEvaluationKeyString(key))
			}
			for expanded := range entry.nonAbstract {
				destination[expanded] = true
			}
		}
	}
	return state, nil
}

func strictSchedulingDeliveryNewACL(ctx context.Context, t *harness.T, owner, grantee *strictSchedulingDenialEndpoint, label string) (*strictSchedulingDeliveryACL, error) {
	baseline, err := strictSchedulingDenialReadResourceMode(ctx, t, owner.client, owner.inbox, label+" baseline", false, true)
	if err != nil {
		return nil, err
	}
	controller := &strictSchedulingDeliveryACL{owner: owner, grantee: grantee, path: baseline.path, baseline: baseline}
	controller.baselineDirect, err = strictSchedulingDeliveryDirectState(owner.client, baseline, grantee)
	if err != nil {
		return nil, err
	}
	if err := strictSchedulingDenialReadCurrent(ctx, t, grantee.client, baseline, label+" baseline current"); err != nil {
		if !strictACEvaluationIsSkip(err) {
			return nil, err
		}
	} else {
		controller.baselineReadable = true
		controller.baselineCurrent = baseline.current
	}
	return controller, nil
}

func (c *strictSchedulingDeliveryACL) verifyRestored(ctx context.Context, t *harness.T, label string) error {
	after, err := strictSchedulingDenialReadResourceMode(ctx, t, c.owner.client, c.path, label, false, true)
	if err != nil {
		return err
	}
	direct, err := strictSchedulingDeliveryDirectState(c.owner.client, after, c.grantee)
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(direct, c.baselineDirect) {
		return fmt.Errorf("grantee direct ACL state differs from baseline")
	}
	err = strictSchedulingDenialReadCurrent(ctx, t, c.grantee.client, after, label+" current")
	if c.baselineReadable {
		if err != nil {
			return err
		}
		if !reflect.DeepEqual(after.current, c.baselineCurrent) {
			return fmt.Errorf("grantee effective privileges differ from baseline")
		}
		return nil
	}
	if err == nil {
		return fmt.Errorf("grantee baseline privileges were unreadable but restored privileges are readable")
	}
	if !strictACEvaluationIsSkip(err) {
		return err
	}
	return nil
}

func (c *strictSchedulingDeliveryACL) restore(ctx context.Context, t *harness.T, label string) error {
	if !c.active {
		return nil
	}
	body, err := strictACEvaluationRenderDocument(strictACEvaluationBaselineNodes(c.baseline))
	if err != nil {
		return err
	}
	accepted, err := strictSchedulingDenialSendACL(ctx, t, c.owner.client, c.path, body, label+" restore")
	if err != nil {
		return err
	}
	if !accepted {
		return fmt.Errorf("%s baseline ACL restoration was refused", label)
	}
	firstErr := c.verifyRestored(ctx, t, label+" restored")
	if firstErr == nil {
		c.active = false
		return nil
	}
	if len(c.baselineDirect.grant) != 0 || len(c.baselineDirect.deny) != 0 {
		return firstErr
	}
	nodes := strictACEvaluationBaselineNodes(c.baseline)
	nodes = append(nodes, strictACEvaluationMakeACE(c.grantee.principal, true, nil))
	body, err = strictACEvaluationRenderDocument(nodes)
	if err != nil {
		return err
	}
	accepted, err = strictSchedulingDenialSendACL(ctx, t, c.owner.client, c.path, body, label+" explicit revoke")
	if err != nil {
		return err
	}
	if !accepted {
		return fmt.Errorf("%s explicit ACL revocation was refused", label)
	}
	if err := c.verifyRestored(ctx, t, label+" explicitly revoked"); err != nil {
		return fmt.Errorf("%v; explicit revocation: %w", firstErr, err)
	}
	t.Notef("%s server required an explicit empty grant to restore effective privileges", label)
	c.active = false
	return nil
}

func (c *strictSchedulingDeliveryACL) apply(ctx context.Context, t *harness.T, label string) (result error) {
	required := strictSchedulingDeliveryRequiredCurrent()
	if c.baselineReadable {
		complete := true
		for _, key := range required {
			complete = complete && c.baselineCurrent[key]
		}
		if complete {
			return nil
		}
	}
	privileges := strictSchedulingDeliveryPrivileges()
	for _, key := range privileges {
		entry := c.baseline.tree.nodes[key]
		if entry == nil || entry.abstract {
			return strictACEvaluationFail(t, label, fmt.Errorf("required privilege %s is absent or abstract on %s", strictACEvaluationKeyString(key), c.path))
		}
	}
	var nodes []*strictXMLNode
	for _, ace := range c.baseline.aces {
		matched, err := strictSchedulingDeliveryMatchACE(c.owner.client, c.baseline, ace, c.grantee)
		if err != nil {
			return err
		}
		if !matched {
			if !ace.protected && !ace.inherited {
				nodes = append(nodes, strictACEvaluationCopyXML(ace.raw))
			}
			continue
		}
		if ace.protected || ace.inherited || !ace.grant {
			return harness.NotApplicablef("%s grantee has a protected, inherited, or deny ACE on %s", label, c.path)
		}
		privileges = append(privileges, ace.privileges...)
	}
	seen := map[strictACEvaluationKey]bool{}
	unique := privileges[:0]
	for _, key := range privileges {
		if !seen[key] {
			seen[key] = true
			unique = append(unique, key)
		}
	}
	nodes = append(nodes, strictACEvaluationMakeACE(c.grantee.principal, true, unique))
	body, err := strictACEvaluationRenderDocument(nodes)
	if err != nil {
		return err
	}
	accepted, err := strictSchedulingDenialSendACL(ctx, t, c.owner.client, c.path, body, label)
	if err != nil {
		c.active = true
		if restoreErr := c.restore(ctx, t, label+" request-error"); restoreErr != nil {
			t.Errorf("%s request-error restoration: %v", label, restoreErr)
			return fmt.Errorf("%v; request-error restoration: %w", err, restoreErr)
		}
		return err
	}
	if !accepted {
		verifyErr := c.verifyRestored(ctx, t, label+" refused")
		if verifyErr == nil {
			return harness.NotApplicablef("%s ACL provisioning on %s was refused without mutation", label, c.path)
		}
		c.active = true
		if restoreErr := c.restore(ctx, t, label+" refused-mutation"); restoreErr != nil {
			t.Errorf("%s refused-mutation restoration: %v", label, restoreErr)
		}
		return strictACEvaluationFail(t, label, fmt.Errorf("refused ACL request on %s changed state: %w", c.path, verifyErr))
	}
	c.active = true
	defer func() {
		if result != nil && c.active {
			if err := c.restore(ctx, t, label+" failed-setup"); err != nil {
				t.Errorf("%s failed-setup restoration: %v", label, err)
				result = fmt.Errorf("%v; failed-setup restoration: %w", result, err)
			}
		}
	}()
	after, err := strictSchedulingDenialReadResourceMode(ctx, t, c.owner.client, c.path, label+" read-back", false, true)
	if err != nil {
		return err
	}
	if err := strictSchedulingDenialReadCurrent(ctx, t, c.grantee.client, after, label+" current"); err != nil {
		return err
	}
	if c.baselineReadable {
		expected := map[strictACEvaluationKey]bool{}
		for key := range c.baselineCurrent {
			expected[key] = true
		}
		for _, key := range privileges {
			for expanded := range c.baseline.tree.nodes[key].nonAbstract {
				expected[expanded] = true
			}
		}
		if !reflect.DeepEqual(after.current, expected) {
			return strictACEvaluationFail(t, label, fmt.Errorf("grantee effective privileges differ from the provisioning request"))
		}
		return nil
	}
	for _, key := range required {
		if !after.current[key] {
			return strictACEvaluationFail(t, label, fmt.Errorf("grantee lacks effective privilege %s on %s", strictACEvaluationKeyString(key), c.path))
		}
	}
	return nil
}

func strictSchedulingDeliveryRestoreAll(ctx context.Context, t *harness.T, label string, controllers []*strictSchedulingDeliveryACL) {
	errs := harness.RunCleanup(ctx, label+" delivery ACL cleanup", 60*time.Second, func(cleanupCtx context.Context) []error {
		var errs []error
		for index := len(controllers) - 1; index >= 0; index-- {
			if err := controllers[index].restore(cleanupCtx, t, label+" delivery ACL cleanup"); err != nil {
				errs = append(errs, fmt.Errorf("%s delivery ACL cleanup: %w", label, err))
			}
		}
		return errs
	})
	for _, err := range errs {
		t.Errorf("%v", err)
	}
}

func strictSchedulingDeliverySetup(ctx context.Context, t *harness.T, label string) (func(), error) {
	noop := func() {}
	if !t.Feats.HasACL {
		return noop, nil
	}
	if t.Client == nil || t.Client2 == nil {
		return noop, harness.NotApplicablef("%s scheduling delivery provisioning requires two users", label)
	}
	first, err := strictSchedulingDeliveryDiscover(ctx, t.Client, label+" first user")
	if err != nil {
		return noop, err
	}
	second, err := strictSchedulingDeliveryDiscover(ctx, t.Client2, label+" second user")
	if err != nil {
		return noop, err
	}
	var controllers []*strictSchedulingDeliveryACL
	setupComplete := false
	defer func() {
		if !setupComplete {
			strictSchedulingDeliveryRestoreAll(ctx, t, label+" failed setup", controllers)
		}
	}()
	for _, pair := range []struct {
		label   string
		owner   *strictSchedulingDenialEndpoint
		grantee *strictSchedulingDenialEndpoint
	}{
		{label: label + " first-to-second delivery", owner: second, grantee: first},
		{label: label + " second-to-first delivery", owner: first, grantee: second},
	} {
		controller, err := strictSchedulingDeliveryNewACL(ctx, t, pair.owner, pair.grantee, pair.label)
		if err != nil {
			if strictACEvaluationIsSkip(err) {
				return noop, harness.NotApplicablef("%s: %v", pair.label, err)
			}
			return noop, err
		}
		controllers = append(controllers, controller)
		if err := controller.apply(ctx, t, pair.label); err != nil {
			return noop, err
		}
	}
	setupComplete = true
	return func() {
		strictSchedulingDeliveryRestoreAll(ctx, t, label, controllers)
	}, nil
}

func strictSchedulingDeliveryCase(label string, run func(context.Context, *harness.T) error) func(context.Context, *harness.T) error {
	return func(ctx context.Context, t *harness.T) error {
		cleanup, err := strictSchedulingDeliverySetup(ctx, t, label)
		if err != nil {
			return err
		}
		defer cleanup()
		return run(ctx, t)
	}
}
