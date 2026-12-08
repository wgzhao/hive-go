package hive

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/wgzhao/hive-go/internal/tcliservice"
)

// Execute runs one SQL statement asynchronously and waits for it to finish.
// Statements without a result set return a Result whose Next yields io.EOF.
func (c *Client) Execute(ctx context.Context, sql string) (*Result, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if c.session == nil || c.tc == nil {
		return nil, ErrClosed
	}

	req := tcliservice.NewTExecuteStatementReq()
	req.SessionHandle = c.session
	req.Statement = sql
	req.RunAsync = true
	req.QueryTimeout = int64(c.cfg.QueryTimeout)
	if len(c.cfg.ConfOverlay) > 0 {
		req.ConfOverlay = c.cfg.ConfOverlay
	}

	resp, err := c.tc.ExecuteStatement(ctx, req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, fmt.Errorf("%w: %v", ErrCanceled, err)
		}
		return nil, fmt.Errorf("ExecuteStatement: %w", err)
	}
	if err := statusError("ExecuteStatement", resp.Status); err != nil {
		return nil, err
	}
	if resp.OperationHandle == nil {
		return nil, fmt.Errorf("ExecuteStatement: server returned no operation handle")
	}

	r := &Result{
		client:    c,
		op:        resp.OperationHandle,
		fetchSize: c.cfg.FetchSize,
	}
	r.addInfo(statusInfo(resp.Status))
	c.logQueryID(ctx, r.op)

	if err := r.wait(ctx); err != nil {
		_ = r.Close()
		return nil, err
	}
	return r, nil
}

func (r *Result) wait(ctx context.Context) error {
	verbose := r.client.cfg.Logf != nil
	wantProgress := verbose || r.client.cfg.ProgressFunc != nil
	var lastState tcliservice.TOperationState
	stateLogged := false
	var lastPct float64
	pctLogged := false
	var lastProgressKey string
	opLogDisabled := false

	drainLogs := func(logCtx context.Context) {
		if r.client.cfg.OperationLogFunc == nil || opLogDisabled {
			return
		}
		if err := r.drainOperationLogs(logCtx); err != nil {
			opLogDisabled = true
			if verbose {
				r.client.logf("Operation logs unavailable: %v", err)
			}
		}
	}

	backoff := 50 * time.Millisecond
	for {
		req := tcliservice.NewTGetOperationStatusReq()
		req.OperationHandle = r.op
		if wantProgress {
			getProgress := true
			req.GetProgressUpdate = &getProgress
		}
		resp, err := r.client.tc.GetOperationStatus(ctx, req)
		if err != nil {
			if ctx.Err() != nil {
				return r.cancel()
			}
			return fmt.Errorf("GetOperationStatus: %w", err)
		}
		if err := statusError("GetOperationStatus", resp.Status); err != nil {
			if ctx.Err() != nil {
				return r.cancel()
			}
			return err
		}
		r.addInfo(statusInfo(resp.Status))

		if verbose {
			state := resp.GetOperationState()
			if !stateLogged || state != lastState {
				r.client.logf("Operation state: %s", state.String())
				lastState = state
				stateLogged = true
			}
		}
		if progress := resp.ProgressUpdateResponse; progress != nil {
			update := progressUpdateFromResp(progress)
			if verbose {
				if !pctLogged || update.Percentage != lastPct {
					r.client.logf("Progress: %.1f%% %s", update.Percentage, update.FooterSummary)
					lastPct = update.Percentage
					pctLogged = true
				}
			}
			if r.client.cfg.ProgressFunc != nil && hasProgressContent(progress) {
				key := progressKey(update)
				if key != lastProgressKey {
					r.client.cfg.ProgressFunc(update)
					lastProgressKey = key
				}
			}
		}

		drainLogs(ctx)

		switch resp.GetOperationState() {
		case tcliservice.TOperationState_FINISHED_STATE:
			r.hasResultSet = r.op.GetHasResultSet()
			if resp.IsSetHasResultSet() {
				r.hasResultSet = resp.GetHasResultSet()
			}
			if resp.IsSetNumModifiedRows() {
				r.rowsAffected = resp.GetNumModifiedRows()
				r.hasRowsAffected = r.rowsAffected >= 0
			}
			if !r.hasRowsAffected && r.op.IsSetModifiedRowCount() {
				r.rowsAffected = int64(r.op.GetModifiedRowCount())
				r.hasRowsAffected = r.rowsAffected >= 0
			}
			if !r.hasResultSet {
				r.done = true
				return nil
			}
			return r.loadMetadata(ctx)

		case tcliservice.TOperationState_ERROR_STATE:
			return &ServerError{
				Stage:    "query",
				SQLState: resp.GetSqlState(),
				Code:     resp.GetErrorCode(),
				Message:  resp.GetErrorMessage(),
			}
		case tcliservice.TOperationState_CANCELED_STATE:
			return ErrCanceled
		case tcliservice.TOperationState_CLOSED_STATE:
			return fmt.Errorf("query: operation was closed")
		case tcliservice.TOperationState_TIMEDOUT_STATE:
			return fmt.Errorf("query: operation timed out")
		}

		// PENDING, RUNNING, INITIALIZED, UKNOWN and any future state are
		// treated as "keep waiting".
		select {
		case <-ctx.Done():
			return r.cancel()
		case <-time.After(backoff):
		}
		if backoff < time.Second {
			backoff *= 2
			if backoff > time.Second {
				backoff = time.Second
			}
		}
	}
}

const operationLogFetchType int16 = 1

func (r *Result) drainOperationLogs(ctx context.Context) error {
	if r.client == nil || r.client.tc == nil || r.op == nil {
		return nil
	}
	if ctx.Err() != nil {
		return nil
	}
	for {
		req := tcliservice.NewTFetchResultsReq()
		req.OperationHandle = r.op
		req.Orientation = tcliservice.TFetchOrientation_FETCH_NEXT
		req.MaxRows = 1000
		req.FetchType = operationLogFetchType

		resp, err := r.client.tc.FetchResults(ctx, req)
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		if err := statusError("FetchResults(log)", resp.Status); err != nil {
			return err
		}
		if resp.Results == nil {
			return nil
		}
		rows, err := decodeRowSet(ctx, resp.Results, nil)
		if err != nil {
			return err
		}
		if len(rows) == 0 {
			return nil
		}
		lines := make([]string, 0, len(rows))
		for _, row := range rows {
			if len(row) > 0 && !row[0].Null {
				lines = append(lines, row[0].Text)
			}
		}
		if len(lines) > 0 {
			r.client.cfg.OperationLogFunc(lines)
		}
		if len(rows) < int(req.MaxRows) {
			return nil
		}
	}
}

func progressUpdateFromResp(resp *tcliservice.TProgressUpdateResp) ProgressUpdate {
	pct := resp.GetProgressedPercentage()
	if pct >= 0 && pct <= 1.0 {
		pct *= 100
	}
	return ProgressUpdate{
		Headers:       resp.GetHeaderNames(),
		Rows:          resp.GetRows(),
		Percentage:    pct,
		Status:        resp.GetStatus().String(),
		FooterSummary: resp.GetFooterSummary(),
		StartTime:     resp.GetStartTime(),
	}
}

func hasProgressContent(resp *tcliservice.TProgressUpdateResp) bool {
	if resp == nil {
		return false
	}
	if resp.GetStatus() != tcliservice.TJobExecutionStatus_NOT_AVAILABLE {
		return true
	}
	return len(resp.GetRows()) > 0 || strings.TrimSpace(resp.GetFooterSummary()) != ""
}

func progressKey(u ProgressUpdate) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%.1f|%s|%s", u.Percentage, u.Status, u.FooterSummary)
	for _, row := range u.Rows {
		b.WriteByte('|')
		b.WriteString(strings.Join(row, ","))
	}
	return b.String()
}

func (r *Result) loadMetadata(ctx context.Context) error {
	req := tcliservice.NewTGetResultSetMetadataReq()
	req.OperationHandle = r.op
	resp, err := r.client.tc.GetResultSetMetadata(ctx, req)
	if err != nil {
		if ctx.Err() != nil {
			return r.cancel()
		}
		return fmt.Errorf("GetResultSetMetadata: %w", err)
	}
	if err := statusError("GetResultSetMetadata", resp.Status); err != nil {
		return err
	}
	r.addInfo(statusInfo(resp.Status))

	if resp.Schema == nil {
		r.hasResultSet = false
		r.done = true
		return nil
	}
	r.columns = make([]Column, 0, len(resp.Schema.Columns))
	for _, desc := range resp.Schema.Columns {
		if desc == nil {
			r.columns = append(r.columns, Column{Name: "?", Type: "UNKNOWN"})
			continue
		}
		r.columns = append(r.columns, columnFromDesc(desc))
	}
	return nil
}

func (r *Result) cancel() error {
	if r.client == nil || r.client.tc == nil {
		return ErrCanceled
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	req := tcliservice.NewTCancelOperationReq()
	req.OperationHandle = r.op
	resp, err := r.client.tc.CancelOperation(ctx, req)
	if err != nil {
		return fmt.Errorf("%w (CancelOperation failed: %v)", ErrCanceled, err)
	}
	if err := statusError("CancelOperation", resp.Status); err != nil {
		return fmt.Errorf("%w (%v)", ErrCanceled, err)
	}
	return ErrCanceled
}
