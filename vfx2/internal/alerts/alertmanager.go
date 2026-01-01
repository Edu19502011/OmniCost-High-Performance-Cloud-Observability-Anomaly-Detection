package alerts

import (
	"context"
	"fmt"
	"time"

	"cloud-cost-observability/internal/analytics"
)

// AlertManager gerencia alertas de anomalias e thresholds
type AlertManager struct {
	channels []AlertChannel
	rules    []AlertRule
}

type AlertChannel interface {
	Send(ctx context.Context, alert Alert) error
	Name() string
}

type AlertRule struct {
	ID          string
	Name        string
	Description string
	Condition   AlertCondition
	Severity    analytics.AnomalySeverity
	Cooldown    time.Duration
	Enabled     bool
	lastFired   time.Time
}

type AlertCondition func(ctx context.Context) (bool, string, error)

type Alert struct {
	ID          string
	RuleID      string
	RuleName    string
	Severity    analytics.AnomalySeverity
	Message     string
	Details     map[string]interface{}
	Timestamp   time.Time
	AccountID   string
	ServiceName string
}

func NewAlertManager() *AlertManager {
	return &AlertManager{
		channels: make([]AlertChannel, 0),
		rules:    make([]AlertRule, 0),
	}
}

func (am *AlertManager) AddChannel(channel AlertChannel) {
	am.channels = append(am.channels, channel)
}

func (am *AlertManager) AddRule(rule AlertRule) {
	am.rules = append(am.rules, rule)
}

// EvaluateRules avalia todas as regras e dispara alertas
func (am *AlertManager) EvaluateRules(ctx context.Context) error {
	for i := range am.rules {
		rule := &am.rules[i]
		
		if !rule.Enabled {
			continue
		}

		// Respeita cooldown
		if time.Since(rule.lastFired) < rule.Cooldown {
			continue
		}

		triggered, message, err := rule.Condition(ctx)
		if err != nil {
			continue
		}

		if triggered {
			alert := Alert{
				ID:        fmt.Sprintf("alert-%d", time.Now().Unix()),
				RuleID:    rule.ID,
				RuleName:  rule.Name,
				Severity:  rule.Severity,
				Message:   message,
				Timestamp: time.Now(),
				Details: map[string]interface{}{
					"rule_description": rule.Description,
				},
			}

			if err := am.sendAlert(ctx, alert); err != nil {
				continue
			}

			rule.lastFired = time.Now()
		}
	}

	return nil
}

func (am *AlertManager) sendAlert(ctx context.Context, alert Alert) error {
	for _, channel := range am.channels {
		if err := channel.Send(ctx, alert); err != nil {
			// Log error mas continua enviando para outros canais
			continue
		}
	}
	return nil
}

// SlackChannel envia alertas para Slack
type SlackChannel struct {
	webhookURL string
	username   string
}

func NewSlackChannel(webhookURL, username string) *SlackChannel {
	return &SlackChannel{
		webhookURL: webhookURL,
		username:   username,
	}
}

func (sc *SlackChannel) Name() string {
	return "slack"
}

func (sc *SlackChannel) Send(ctx context.Context, alert Alert) error {
	// Implementação simplificada - em produção usar SDK do Slack
	payload := map[string]interface{}{
		"username": sc.username,
		"text":     fmt.Sprintf("🚨 *%s*\n%s", alert.RuleName, alert.Message),
		"attachments": []map[string]interface{}{
			{
				"color": getSeverityColor(alert.Severity),
				"fields": []map[string]interface{}{
					{
						"title": "Severity",
						"value": string(alert.Severity),
						"short": true,
					},
					{
						"title": "Time",
						"value": alert.Timestamp.Format(time.RFC3339),
						"short": true,
					},
				},
			},
		},
	}

	_ = payload // POST to sc.webhookURL
	return nil
}

// EmailChannel envia alertas por email
type EmailChannel struct {
	smtpHost string
	smtpPort int
	from     string
	to       []string
}

func NewEmailChannel(smtpHost string, smtpPort int, from string, to []string) *EmailChannel {
	return &EmailChannel{
		smtpHost: smtpHost,
		smtpPort: smtpPort,
		from:     from,
		to:       to,
	}
}

func (ec *EmailChannel) Name() string {
	return "email"
}

func (ec *EmailChannel) Send(ctx context.Context, alert Alert) error {
	// Implementação simplificada - em produção usar SMTP
	subject := fmt.Sprintf("[%s] %s", alert.Severity, alert.RuleName)
	body := fmt.Sprintf(`
Alert: %s
Severity: %s
Message: %s
Time: %s

Details:
%v
	`, alert.RuleName, alert.Severity, alert.Message, alert.Timestamp, alert.Details)

	_ = subject
	_ = body
	// Enviar email via SMTP
	return nil
}

// PagerDutyChannel envia alertas para PagerDuty
type PagerDutyChannel struct {
	integrationKey string
}

func NewPagerDutyChannel(integrationKey string) *PagerDutyChannel {
	return &PagerDutyChannel{
		integrationKey: integrationKey,
	}
}

func (pdc *PagerDutyChannel) Name() string {
	return "pagerduty"
}

func (pdc *PagerDutyChannel) Send(ctx context.Context, alert Alert) error {
	// Implementação simplificada - em produção usar API do PagerDuty
	event := map[string]interface{}{
		"routing_key":  pdc.integrationKey,
		"event_action": "trigger",
		"payload": map[string]interface{}{
			"summary":  alert.Message,
			"severity": string(alert.Severity),
			"source":   "cost-observability",
		},
	}

	_ = event
	// POST to PagerDuty Events API
	return nil
}

// WebhookChannel envia alertas para webhook customizado
type WebhookChannel struct {
	url     string
	headers map[string]string
}

func NewWebhookChannel(url string, headers map[string]string) *WebhookChannel {
	return &WebhookChannel{
		url:     url,
		headers: headers,
	}
}

func (wc *WebhookChannel) Name() string {
	return "webhook"
}

func (wc *WebhookChannel) Send(ctx context.Context, alert Alert) error {
	// POST alert to webhook URL
	return nil
}

func getSeverityColor(severity analytics.AnomalySeverity) string {
	switch severity {
	case analytics.SeverityCritical:
		return "danger"
	case analytics.SeverityHigh:
		return "warning"
	case analytics.SeverityMedium:
		return "#FFA500"
	default:
		return "good"
	}
}

// Regras de alerta pré-definidas
func CreateDefaultRules(detector *analytics.AnomalyDetector, accountID string) []AlertRule {
	return []AlertRule{
		{
			ID:          "cost-spike",
			Name:        "Cost Spike Detected",
			Description: "Daily cost increased significantly",
			Severity:    analytics.SeverityHigh,
			Cooldown:    6 * time.Hour,
			Enabled:     true,
			Condition: func(ctx context.Context) (bool, string, error) {
				anomalies, err := detector.DetectAnomalies(ctx, accountID, 7)
				if err != nil {
					return false, "", err
				}

				for _, anomaly := range anomalies {
					if anomaly.Severity == analytics.SeverityHigh || anomaly.Severity == analytics.SeverityCritical {
						msg := fmt.Sprintf("Cost spike detected: $%.2f (expected $%.2f)", 
							anomaly.ActualCost, anomaly.ExpectedCost)
						return true, msg, nil
					}
				}

				return false, "", nil
			},
		},
		{
			ID:          "budget-threshold",
			Name:        "Budget Threshold Exceeded",
			Description: "Monthly budget threshold exceeded",
			Severity:    analytics.SeverityCritical,
			Cooldown:    24 * time.Hour,
			Enabled:     true,
			Condition: func(ctx context.Context) (bool, string, error) {
				// Implementar lógica de budget
				return false, "", nil
			},
		},
		{
			ID:          "idle-resources",
			Name:        "Idle Resources Detected",
			Description: "Resources running with low utilization",
			Severity:    analytics.SeverityMedium,
			Cooldown:    24 * time.Hour,
			Enabled:     true,
			Condition: func(ctx context.Context) (bool, string, error) {
				// Implementar detecção de recursos ociosos
				return false, "", nil
			},
		},
	}
}
