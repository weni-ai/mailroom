package runtime

import (
	"encoding/csv"
	"io"
	"net"
	"os"
	"strings"

	"github.com/nyaruka/goflow/utils"
	"github.com/pkg/errors"
	"gopkg.in/go-playground/validator.v9"
)

func init() {
	utils.RegisterValidatorAlias("session_storage", "eq=db|eq=s3", func(e validator.FieldError) string { return "is not a valid session storage mode" })
}

// Config is our top level configuration object
type Config struct {
	DB         string `validate:"url,startswith=postgres:"           help:"URL for your Postgres database"`
	ReadonlyDB string `validate:"omitempty,url,startswith=postgres:" help:"URL of optional connection to readonly database instance"`
	DBPoolSize int    `                                              help:"the size of our db pool"`
	Redis      string `validate:"url,startswith=redis:"              help:"URL for your Redis instance"`
	Elastic    string `validate:"url"                                help:"URL for your ElasticSearch service"`
	SentryDSN  string `                                              help:"the DSN used for logging errors to Sentry"`

	Address          string `help:"the address to bind our web server to"`
	Port             int    `help:"the port to bind our web server to"`
	AuthToken        string `help:"the token clients will need to authenticate web requests"`
	Domain           string `help:"the domain that mailroom is listening on"`
	AttachmentDomain string `help:"the domain that will be used for relative attachment"`

	BatchWorkers                     int `help:"the number of go routines that will be used to handle batch events"`
	HandlerWorkers                   int `help:"the number of go routines that will be used to handle messages"`
	FlowBatchWorkers                 int `help:"the number of go routines that will be used to handle flow batch events"`
	WppBroadcastBatchWorkers         int `help:"the number of go routines that will be used to handle wpp broadcast batch events"`
	TemplateBatchWorkers             int `help:"the number of go routines that will be used to handle template batch events"`
	TemplateNotificationBatchWorkers int `help:"the number of go routines that will be used to handle template notification batch events"`
	RabbitmqPublishWorkers           int `help:"the number of go routines that will be used to publish to RabbitMQ asynchronously"`

	RetryPendingMessages bool `help:"whether to requeue pending messages older than five minutes to retry"`

	WebhooksTimeout              int     `help:"the timeout in milliseconds for webhook calls from engine"`
	WebhooksMaxRetries           int     `help:"the number of times to retry a failed webhook call"`
	WebhooksMaxBodyBytes         int     `help:"the maximum size of bytes to a webhook call response body"`
	WebhooksInitialBackoff       int     `help:"the initial backoff in milliseconds when retrying a failed webhook call"`
	WebhooksBackoffJitter        float64 `help:"the amount of jitter to apply to backoff times"`
	WebhooksHealthyResponseLimit int     `help:"the limit in milliseconds for webhook response to be considered healthy"`

	SMTPServer           string `help:"the smtp configuration for sending emails ex: smtp://user%40password@server:port/?from=foo%40gmail.com"`
	DisallowedNetworks   string `help:"comma separated list of IP addresses and networks which engine can't make HTTP calls to"`
	MaxStepsPerSprint    int    `help:"the maximum number of steps allowed per engine sprint"`
	MaxResumesPerSession int    `help:"the maximum number of resumes allowed per engine session"`
	MaxValueLength       int    `help:"the maximum size in characters for contact field values and run result values"`
	SessionStorage       string `validate:"omitempty,session_storage"         help:"where to store session output (s3|db)"`

	S3Endpoint           string `help:"the S3 endpoint we will write attachments to"`
	S3Region             string `help:"the S3 region we will write attachments to"`
	S3MediaBucket        string `help:"the S3 bucket we will write attachments to"`
	S3MediaPrefix        string `help:"the prefix that will be added to attachment filenames"`
	S3MediaPrefixZendesk string `help:"the prefix that will be added to file attachment names for Zendesk tickets"`

	ZendeskMarketplaceName    string `help:"the app name for Zendesk Marketplace API headers"`
	ZendeskMarketplaceOrgID   string `help:"the organization ID for Zendesk Marketplace API headers"`
	ZendeskMarketplaceAppID   string `help:"the app ID for Zendesk Marketplace API headers"`
	ZendeskClientID           string `help:"the OAuth client ID for Zendesk Global OAuth"`
	ZendeskClientSecret       string `help:"the OAuth client secret for Zendesk Global OAuth"`
	ZendeskTicketSync         bool   `help:"when true, periodically close open mailroom tickets that are solved or closed in Zendesk"`
	ZendeskTicketSyncInterval int    `help:"hours between Zendesk ticket sync runs; default 12"`
	S3SessionBucket           string `help:"the S3 bucket we will write attachments to"`
	S3SessionPrefix           string `help:"the prefix that will be added to attachment filenames"`
	S3DisableSSL              bool   `help:"whether we disable SSL when accessing S3. Should always be set to False unless you're hosting an S3 compatible service within a secure internal network"`
	S3ForcePathStyle          bool   `help:"whether we force S3 path style. Should generally need to default to False unless you're hosting an S3 compatible service"`

	S3SignedBuckets          string `help:"comma separated list of buckets, besides S3MediaBucket, whose attachment URLs are presigned before being sent to external services"`
	S3PresignedURLExpiration int    `validate:"min=1,max=168" help:"the number of hours presigned attachment URLs are valid for (1 to 168). With IRSA a URL is only valid until the role session that signed it expires"`

	MediaLinkSecret         string `help:"HMAC secret for durable /mr/media links. Empty keeps presigned URLs on ticketer payloads"`
	MediaLinkSecretPrevious string `help:"previous media-link HMAC secret, still accepted for verification during rotation"`

	AWSAccessKeyID            string `help:"the access key id to use when authenticating S3"`
	AWSSecretAccessKey        string `help:"the secret access key id to use when authenticating S3"`
	AWSForceStaticCredentials bool   `help:"when true, use AWSAccessKeyID and AWSSecretAccessKey instead of IRSA even if web identity env vars are present"`

	LibratoUsername string `help:"the username that will be used to authenticate to Librato"`
	LibratoToken    string `help:"the token that will be used to authenticate to Librato"`

	FCMKey            string `help:"the FCM API key used to notify Android relayers to sync"`
	MailgunSigningKey string `help:"the signing key used to validate requests from mailgun"`

	InstanceName        string `help:"the unique name of this instance used for analytics"`
	LogLevel            string `help:"the logging level courier should use"`
	UUIDSeed            int    `help:"seed to use for UUID generation in a testing environment"`
	Version             string `help:"the version of this mailroom install"`
	TimeoutTime         int    `help:"the amount of time to between every timeout queued"`
	WenichatsServiceURL string `help:"wenichats external api url for ticketer service integration"`

	FlowStartBatchTimeout int `help:"timeout config for flow start batch"`
	FlowStartBatchSize    int `help:"size of flow start batch"`

	ZeroshotAPIToken string `help:"secret token for zeroshot API authentication and authorization"`
	ZeroshotAPIUrl   string `help:"zeroshot API base url"`

	ChatgptKey     string `help:"chat gpt api key"`
	ChatgptBaseURL string `help:"chat gpt base url"`

	WenigptAuthToken string `help:"wenigpt authorization token"`
	WenigptCookie    string `help:"wenigpt cookie"`
	WenigptBaseURL   string `help:"wenigpt url"`

	SentenxBaseURL string `help:"sentenx base url"`

	RouterBaseURL   string `help:"router base url"`
	RouterAuthToken string `help:"router authorization token"`

	WhatsappSystemUserToken string `help:"WhatsApp system user token"`
	MetaWebhookURL          string `help:"Meta webhook URL"`

	ShutdownToleranceTime int `help:"Shutdown tolerance time(in seconds)"`

	OidcRpClientID      string `help:"OIDC RP Client ID"`
	OidcRpClientSecret  string `help:"OIDC RP Client Secret"`
	OidcOpTokenEndpoint string `help:"OIDC OP Token Endpoint"`

	RabbitmqURL               string `help:"rabbitmq url"`
	RabbitmqTicketsExchange   string `help:"rabbitmq exchange name for ticket messages"`
	RabbitmqTicketsRoutingKey string `help:"rabbitmq routing key for ticket messages"`

	RabbitmqPublishMaxAttempts     int `help:"max attempts for async RabbitMQ publish tasks"`
	RabbitmqPublishDelayIntervalMs int `help:"fixed delay in ms between async RabbitMQ publish retries"`

	SqsPublishEnabled         bool   `help:"whether SQS publish is enabled"`
	SqsAccessKeyID            string `help:"AWS access key ID for SQS (uses AWSAccessKeyID if not set)"`
	SqsSecretAccessKey        string `help:"AWS secret access key for SQS (uses AWSSecretAccessKey if not set)"`
	SqsRegion                 string `help:"AWS region for SQS"`
	SqsEndpoint               string `help:"SQS endpoint URL (optional, for LocalStack or custom endpoints)"`
	SqsPublishWorkers         int    `help:"the number of go routines that will be used to publish to SQS asynchronously"`
	SqsPublishMaxAttempts     int    `help:"max attempts for async SQS publish tasks"`
	SqsPublishDelayIntervalMs int    `help:"base delay in ms between async SQS publish retries, doubled after each failed attempt up to 1 minute"`
	SqsTicketsQueueURL        string `help:"SQS queue URL for ticket messages"`

	ProcessingTTL int `help:"base processing task TTL in seconds"`

	WenichatsAuthToken string `help:"wenichats authorization token"`

	HumanSupportAuthorSecret             string `help:"secret of the HMAC that makes the opaque id of the human support agent (author) in the Shopping Assistant, empty degrades the author to its type only"`
	HumanSupportEmitTimeoutMs            int    `validate:"min=1"                             help:"the maximum time in milliseconds to queue a human support action to courier"`
	HumanSupportPendingMaxAttempts       int    `validate:"min=1"                             help:"the maximum number of attempts to queue a pending human support milestone (started/ended)"`
	HumanSupportPendingBackoffSeconds    int    `validate:"min=1"                             help:"the initial backoff in seconds between attempts to queue a pending human support milestone, doubled on each failure"`
	HumanSupportPendingBackoffMaxSeconds int    `validate:"min=1,gtefield=HumanSupportPendingBackoffSeconds" help:"the maximum backoff in seconds between attempts to queue a pending human support milestone"`
	HumanSupportPendingTTLHours          int    `validate:"min=1"                             help:"how long in hours a pending human support milestone is kept"`
	HumanSupportPendingIntervalSeconds   int    `validate:"min=1"                             help:"how often in seconds the job that requeues pending human support milestones runs"`
	HumanSupportPendingBatchSize         int    `validate:"min=1"                             help:"the maximum number of pending human support milestones processed per run of the job"`
}

// NewDefaultConfig returns a new default configuration object
func NewDefaultConfig() *Config {
	hostname, _ := os.Hostname()

	return &Config{
		DB:         "postgres://temba:temba@localhost/temba?sslmode=disable&Timezone=UTC",
		ReadonlyDB: "",
		DBPoolSize: 36,
		Redis:      "redis://localhost:6379/15",
		Elastic:    "http://localhost:9200",

		Address: "localhost",
		Port:    8090,

		BatchWorkers:                     4,
		HandlerWorkers:                   32,
		FlowBatchWorkers:                 8,
		WppBroadcastBatchWorkers:         4,
		TemplateBatchWorkers:             4,
		TemplateNotificationBatchWorkers: 4,
		RabbitmqPublishWorkers:           2,
		RetryPendingMessages:             true,

		WebhooksTimeout:              15000,
		WebhooksMaxRetries:           2,
		WebhooksMaxBodyBytes:         1024 * 1024, // 1MB
		WebhooksInitialBackoff:       5000,
		WebhooksBackoffJitter:        0.5,
		WebhooksHealthyResponseLimit: 10000,

		SMTPServer:           "",
		DisallowedNetworks:   `127.0.0.1,::1,10.0.0.0/8,172.16.0.0/12,192.168.0.0/16,169.254.0.0/16,fe80::/10`,
		MaxStepsPerSprint:    100,
		MaxResumesPerSession: 250,
		MaxValueLength:       640,
		SessionStorage:       "db",

		S3Endpoint:       "https://s3.amazonaws.com",
		S3Region:         "us-east-1",
		S3MediaBucket:    "mailroom-media",
		S3MediaPrefix:    "/media/",
		S3SessionBucket:  "mailroom-sessions",
		S3SessionPrefix:  "/",
		S3DisableSSL:     false,
		S3ForcePathStyle: false,

		S3SignedBuckets:          "",
		S3PresignedURLExpiration: 24,

		AWSAccessKeyID:            "",
		AWSSecretAccessKey:        "",
		AWSForceStaticCredentials: false,

		InstanceName:        hostname,
		LogLevel:            "error",
		UUIDSeed:            0,
		Version:             "Dev",
		TimeoutTime:         15,
		WenichatsServiceURL: "https://chats-engine.dev.cloud.weni.ai/v1/external",

		FlowStartBatchTimeout: 15,
		FlowStartBatchSize:    100,

		ZeroshotAPIToken: "",
		ZeroshotAPIUrl:   "http://engine-ai.dev.cloud.weni.ai",

		ChatgptBaseURL:  "https://api.openai.com",
		SentenxBaseURL:  "https://sentenx.weni.ai",
		RouterBaseURL:   "https://nexus.stg.cloud.weni.ai",
		RouterAuthToken: "",

		WhatsappSystemUserToken: "",
		MetaWebhookURL:          "https://graph.facebook.com/v21.0",

		ShutdownToleranceTime: 10,

		OidcRpClientID:      "1234567890",
		OidcRpClientSecret:  "1234567890",
		OidcOpTokenEndpoint: "https://auth.weni.ai/oauth/token",

		RabbitmqURL:               "amqp://guest:guest@localhost:5672/",
		RabbitmqTicketsExchange:   "tickets.topic",
		RabbitmqTicketsRoutingKey: "create",

		// Retry every 2 seconds up to 2 hours by default (3600 attempts)
		RabbitmqPublishMaxAttempts:     3600,
		RabbitmqPublishDelayIntervalMs: 2000,

		SqsPublishEnabled:         true,
		SqsAccessKeyID:            "",
		SqsSecretAccessKey:        "",
		SqsRegion:                 "us-east-1",
		SqsEndpoint:               "",
		SqsPublishWorkers:         2,
		SqsPublishMaxAttempts:     10,
		SqsPublishDelayIntervalMs: 2000,
		SqsTicketsQueueURL:        "http://sqs.us-east-1.localhost.localstack.cloud:4566/000000000000/flows-tickets",

		ProcessingTTL:             120,
		ZendeskTicketSyncInterval: 12,

		WenichatsAuthToken: "",

		HumanSupportAuthorSecret:             "",
		HumanSupportEmitTimeoutMs:            1000,
		HumanSupportPendingMaxAttempts:       8,
		HumanSupportPendingBackoffSeconds:    30,
		HumanSupportPendingBackoffMaxSeconds: 900,
		HumanSupportPendingTTLHours:          24,
		HumanSupportPendingIntervalSeconds:   30,
		HumanSupportPendingBatchSize:         100,
	}
}

// Validate validates the config
func (c *Config) Validate() error {
	if err := utils.Validate(c); err != nil {
		return err
	}

	if _, _, err := c.ParseDisallowedNetworks(); err != nil {
		return errors.Wrap(err, "unable to parse 'DisallowedNetworks'")
	}
	return nil
}

// ParseDisallowedNetworks parses the list of IPs and IP networks (written in CIDR notation)
func (c *Config) ParseDisallowedNetworks() ([]net.IP, []*net.IPNet, error) {
	addrs, err := csv.NewReader(strings.NewReader(c.DisallowedNetworks)).Read()
	if err != nil && err != io.EOF {
		return nil, nil, err
	}

	ips := make([]net.IP, 0, len(addrs))
	ipNets := make([]*net.IPNet, 0, len(addrs))

	for _, addr := range addrs {
		if strings.Contains(addr, "/") {
			_, ipNet, err := net.ParseCIDR(addr)
			if err != nil {
				return nil, nil, errors.Errorf("couldn't parse '%s' as an IP network", addr)
			}
			ipNets = append(ipNets, ipNet)
		} else {
			ip := net.ParseIP(addr)
			if ip == nil {
				return nil, nil, errors.Errorf("couldn't parse '%s' as an IP address", addr)
			}
			ips = append(ips, ip)
		}
	}

	return ips, ipNets, nil
}
