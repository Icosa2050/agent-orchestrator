package report

import (
	"context"
	"slices"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// Router decides, per claimed batch, whether reports go somewhere other
// than the project's local orchestrator. Fork: fleet seam (FORK.md); the fork
// hands reports of fleet-routed projects to their remote master (PR-D).
//
// Route runs after the batch is claimed and before any local orchestrator
// lookup. It must be idempotent per report: a crash between Route and the
// acknowledgement leaves the batch claimed, the next daemon start requeues it,
// and Route sees the same reports again. Route may be called concurrently
// (the delivery loop and a Chat piggyback), so it must be safe for that. It
// gets a copy of the batch.
type Router interface {
	// Route returns handled=true when it took the batch; the coordinator then
	// acknowledges it with no Submit, no Interrupt and no local wake.
	// handled=false keeps today's local delivery. An error defers the batch
	// by the retry delay, so a failing route never holds up other projects.
	Route(ctx context.Context, projectID domain.ProjectID, batch []domain.ReportRecord) (handled bool, err error)
}

// routeClaimed offers a claimed lane batch to the router before any local
// recipient lookup, so a routed project needs no local orchestrator.
// handled=true means the batch is settled here: acknowledged when the router
// took it, or deferred by the retry delay when the router failed (err is then
// only a failed defer). handled=false keeps upstream's local delivery.
func (c *Coordinator) routeClaimed(ctx context.Context, batch PreparedBatch) (bool, error) {
	handled, err := c.router.Route(ctx, batch.ProjectID, cloneReports(batch.Reports))
	if err != nil {
		// Like a busy orchestrator: back off and let RunDue go on to other
		// lanes. The failure is kept as the batch's last error.
		return true, c.deferRouted(ctx, batch, err)
	}
	if !handled {
		return false, nil
	}
	nAcked, err := c.store.AcknowledgeReportBatch(ctx, batch.ProjectID, batch.Token, c.now().UTC(), "")
	if err != nil {
		return true, err
	}
	c.noteAcknowledged(batch, nAcked)
	return true, nil
}

// noteAcknowledged records an accepted batch on its lane: its failure
// checkpoint counts as delivered and a separate pending batch need not wait out
// the early-flush hold. The caller holds c.mu.
func (c *Coordinator) noteAcknowledged(batch PreparedBatch, nAcked int) {
	lane := batch.lane()
	if nAcked > 0 && batch.UndeliveredReports > 0 && batch.FailureCheckpoint > c.failureAckedSeq[lane] {
		c.failureAckedSeq[lane] = batch.FailureCheckpoint
	}
	delete(c.earlyHold, lane)
}

// routePiggyback keeps routed reports out of a local Chat turn. It runs
// without c.mu and takes it only for the acknowledgement bookkeeping. A routed
// batch is acknowledged and nothing is appended. A router failure defers
// the batch for RunDue to retry and appends nothing. The user's message is
// never refused because of routing: a failed release or acknowledgement only
// leaves the batch claimed, which daemon start requeues (RequeueClaimedReports)
// and Route treats idempotently.
func (c *Coordinator) routePiggyback(ctx context.Context, batch PreparedBatch) (PreparedBatch, error) {
	if len(batch.Reports) == 0 {
		return batch, nil
	}
	handled, err := c.router.Route(ctx, batch.ProjectID, cloneReports(batch.Reports))
	switch {
	case err != nil:
		_ = c.deferRouted(ctx, batch, err)
	case handled:
		if nAcked, err := c.store.AcknowledgeReportBatch(ctx, batch.ProjectID, batch.Token, c.now().UTC(), ""); err == nil {
			c.mu.Lock()
			c.noteAcknowledged(batch, nAcked)
			c.mu.Unlock()
		}
	default:
		return batch, nil
	}
	return PreparedBatch{}, nil
}

// deferRouted makes a batch the router failed on pending again after the
// retry delay, behind every report already due. A failed defer leaves it
// claimed until daemon start.
func (c *Coordinator) deferRouted(ctx context.Context, batch PreparedBatch, cause error) error {
	_, err := c.store.DeferReportBatch(ctx, batch.ProjectID, batch.Token, c.now().UTC().Add(c.retryDelay), "route reports: "+cause.Error())
	return err
}

// cloneReports copies the batch, including each report's outputs, so a router
// cannot change what local delivery renders.
func cloneReports(reports []domain.ReportRecord) []domain.ReportRecord {
	out := slices.Clone(reports)
	for i := range out {
		out[i].Outputs = slices.Clone(out[i].Outputs)
	}
	return out
}
