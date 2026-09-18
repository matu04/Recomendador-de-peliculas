package recommendations

import (
	"time"

	"github.com/google/uuid"
)

// Status refleja el enum recommendation_status de PostgreSQL, que es la
// fuente de verdad de las transiciones válidas.
type Status string

const (
	StatusPending    Status = "PENDING"
	StatusProcessing Status = "PROCESSING"
	StatusRetrying   Status = "RETRYING"
	StatusCompleted  Status = "COMPLETED"
	StatusFailed     Status = "FAILED"
)

type Request struct {
	ID        uuid.UUID
	UserID    uuid.UUID
	Status    Status
	Attempts  int
	LastError *string
	CreatedAt time.Time
	UpdatedAt time.Time
}
