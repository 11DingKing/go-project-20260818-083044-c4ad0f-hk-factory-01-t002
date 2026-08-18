package domain

import "time"

// ActorRole identifies the party performing an action.
type ActorRole string

const (
	RoleShipOperator ActorRole = "ship_operator"
	RoleTerminalOp   ActorRole = "terminal_operator"
	RoleSettlement   ActorRole = "settlement_center"
	RoleTariffOffice ActorRole = "tariff_office"
	RoleSystem       ActorRole = "system"
)

// ActionType classifies audit events.
type ActionType string

const (
	ActionRegister   ActionType = "register"
	ActionSubmit     ActionType = "submit"
	ActionAmend      ActionType = "amend"
	ActionGenerate   ActionType = "generate"
	ActionReview     ActionType = "review"
	ActionConfirm    ActionType = "confirm"
	ActionDispute    ActionType = "dispute"
	ActionAdjudicate ActionType = "adjudicate"
	ActionReverse    ActionType = "reverse"
	ActionActivate   ActionType = "activate"
	ActionSupersede  ActionType = "supersede"
	ActionSnapshot   ActionType = "snapshot"
	ActionCompact    ActionType = "compact"
	ActionRecover    ActionType = "recover"
)

// AuditRecord captures who did what, when, to which entity.
type AuditRecord struct {
	ID         string     `json:"id"`
	ActorID    string     `json:"actor_id"`
	ActorRole  ActorRole  `json:"actor_role"`
	Action     ActionType `json:"action"`
	EntityType string     `json:"entity_type"`
	EntityID   string     `json:"entity_id"`
	Before     string     `json:"before,omitempty"` // JSON snapshot before
	After      string     `json:"after,omitempty"`  // JSON snapshot after
	TraceID    string     `json:"trace_id,omitempty"`
	Timestamp  time.Time  `json:"timestamp"`
}
