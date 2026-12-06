package mcptest

import (
	"fmt"
	"sync"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// progressLog collects the progress notifications a client receives, by
// progress token.
type progressLog struct {
	mu      sync.Mutex
	next    int
	updates map[any][]*sdk.ProgressNotificationParams
}

func (l *progressLog) nextToken() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.next++

	return fmt.Sprintf("mcptest-%d", l.next)
}

func (l *progressLog) add(params *sdk.ProgressNotificationParams) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.updates[params.ProgressToken] = append(l.updates[params.ProgressToken], params)
}

// take returns and forgets the updates sent for token.
func (l *progressLog) take(token string) []*sdk.ProgressNotificationParams {
	l.mu.Lock()
	defer l.mu.Unlock()
	updates := l.updates[token]
	delete(l.updates, token)

	return updates
}
