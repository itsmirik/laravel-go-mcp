package mcp

import (
	"context"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

type progressKey struct{}

// progressReporter sends progress for one tool call to the client that made
// it.
type progressReporter struct {
	session *sdk.ServerSession
	token   any
}

// withProgress returns ctx carrying a reporter for req, when its client asked
// for progress with a progress token.
func withProgress(ctx context.Context, req *sdk.CallToolRequest) context.Context {
	token := req.Params.GetProgressToken()
	if token == nil || req.Session == nil {
		return ctx
	}

	return context.WithValue(ctx, progressKey{}, progressReporter{session: req.Session, token: token})
}

// Progress tells the agent how far a long-running tool call has come, such
// as 40 of 100 rows imported. Call it from a tool's handler with the handler's
// ctx; pass 0 as total when the total is unknown, and "" to send no message:
//
//	for i, row := range rows {
//		if err := mcp.Progress(ctx, float64(i+1), float64(len(rows)), "Importing rows"); err != nil {
//			return nil, err
//		}
//		...
//	}
//
// Progress does nothing when the client didn't ask for progress. Over HTTP,
// a call that asks for progress is answered as an event stream, so updates
// reach the agent before the result.
func Progress(ctx context.Context, progress, total float64, message string) error {
	reporter, ok := ctx.Value(progressKey{}).(progressReporter)
	if !ok {
		return nil
	}

	return reporter.session.NotifyProgress(ctx, &sdk.ProgressNotificationParams{
		ProgressToken: reporter.token,
		Progress:      progress,
		Total:         total,
		Message:       message,
	})
}
