package signals

// Tech is one product or technology we look for in job descriptions.
// Patterns are regular expressions matched case-insensitively on word
// boundaries unless CaseSensitive is set (for names that are also common words).
type Tech struct {
	Key           string
	Label         string
	Category      string
	Patterns      []string
	CaseSensitive bool
}

// Categories, roughly in the order a sales team cares about them.
const (
	CatCRM       = "crm"
	CatSalesTool = "sales-tool"
	CatMarketing = "marketing"
	CatSupport   = "support"
	CatData      = "data"
	CatBI        = "bi"
	CatCloud     = "cloud"
	CatDevOps    = "devops"
	CatDatabase  = "database"
	CatLanguage  = "language"
	CatFrontend  = "frontend"
	CatAI        = "ai"
	CatSecurity  = "security"
	CatFinance   = "finance"
	CatHR        = "hr"
	CatProduct   = "product"
)

// Dictionary is the built-in list. Keep keys stable: they are stored.
var Dictionary = []Tech{
	// CRM and sales tools
	{Key: "salesforce", Label: "Salesforce", Category: CatCRM, Patterns: []string{`salesforce`, `sfdc`}},
	{Key: "hubspot", Label: "HubSpot", Category: CatCRM, Patterns: []string{`hubspot`}},
	{Key: "pipedrive", Label: "Pipedrive", Category: CatCRM, Patterns: []string{`pipedrive`}},
	{Key: "dynamics", Label: "Microsoft Dynamics", Category: CatCRM, Patterns: []string{`dynamics 365`, `microsoft dynamics`}},
	{Key: "attio", Label: "Attio", Category: CatCRM, Patterns: []string{`attio`}},
	{Key: "close", Label: "Close CRM", Category: CatCRM, Patterns: []string{`close\.com`, `close crm`}},
	{Key: "outreach", Label: "Outreach", Category: CatSalesTool, Patterns: []string{`outreach\.io`, `outreach \(sales`}},
	{Key: "salesloft", Label: "Salesloft", Category: CatSalesTool, Patterns: []string{`salesloft`}},
	{Key: "apollo", Label: "Apollo.io", Category: CatSalesTool, Patterns: []string{`apollo\.io`}},
	{Key: "gong", Label: "Gong", Category: CatSalesTool, Patterns: []string{`Gong`}, CaseSensitive: true},
	{Key: "clari", Label: "Clari", Category: CatSalesTool, Patterns: []string{`clari`}},
	{Key: "zoominfo", Label: "ZoomInfo", Category: CatSalesTool, Patterns: []string{`zoominfo`}},
	{Key: "linkedin-sales-navigator", Label: "LinkedIn Sales Navigator", Category: CatSalesTool, Patterns: []string{`sales navigator`}},
	{Key: "clay", Label: "Clay", Category: CatSalesTool, Patterns: []string{`clay\.com`, `Clay`}, CaseSensitive: true},
	{Key: "instantly", Label: "Instantly", Category: CatSalesTool, Patterns: []string{`instantly\.ai`}},
	{Key: "lemlist", Label: "lemlist", Category: CatSalesTool, Patterns: []string{`lemlist`}},
	{Key: "chorus", Label: "Chorus", Category: CatSalesTool, Patterns: []string{`chorus\.ai`}},
	{Key: "cpq", Label: "CPQ", Category: CatSalesTool, Patterns: []string{`cpq`}},
	{Key: "docusign", Label: "DocuSign", Category: CatSalesTool, Patterns: []string{`docusign`}},

	// Marketing
	{Key: "marketo", Label: "Marketo", Category: CatMarketing, Patterns: []string{`marketo`}},
	{Key: "pardot", Label: "Pardot", Category: CatMarketing, Patterns: []string{`pardot`, `account engagement`}},
	{Key: "braze", Label: "Braze", Category: CatMarketing, Patterns: []string{`braze`}},
	{Key: "iterable", Label: "Iterable", Category: CatMarketing, Patterns: []string{`Iterable`}, CaseSensitive: true},
	{Key: "customerio", Label: "Customer.io", Category: CatMarketing, Patterns: []string{`customer\.io`}},
	{Key: "mailchimp", Label: "Mailchimp", Category: CatMarketing, Patterns: []string{`mailchimp`}},
	{Key: "klaviyo", Label: "Klaviyo", Category: CatMarketing, Patterns: []string{`klaviyo`}},
	{Key: "segment", Label: "Segment", Category: CatMarketing, Patterns: []string{`segment\.(io|com)`, `twilio segment`}},
	{Key: "6sense", Label: "6sense", Category: CatMarketing, Patterns: []string{`6sense`}},
	{Key: "demandbase", Label: "Demandbase", Category: CatMarketing, Patterns: []string{`demandbase`}},
	{Key: "google-ads", Label: "Google Ads", Category: CatMarketing, Patterns: []string{`google ads`, `adwords`}},
	{Key: "webflow", Label: "Webflow", Category: CatMarketing, Patterns: []string{`webflow`}},
	{Key: "contentful", Label: "Contentful", Category: CatMarketing, Patterns: []string{`contentful`}},
	{Key: "amplitude", Label: "Amplitude", Category: CatProduct, Patterns: []string{`amplitude`}},
	{Key: "mixpanel", Label: "Mixpanel", Category: CatProduct, Patterns: []string{`mixpanel`}},
	{Key: "posthog", Label: "PostHog", Category: CatProduct, Patterns: []string{`posthog`}},
	{Key: "pendo", Label: "Pendo", Category: CatProduct, Patterns: []string{`pendo`}},
	{Key: "launchdarkly", Label: "LaunchDarkly", Category: CatProduct, Patterns: []string{`launchdarkly`}},
	{Key: "figma", Label: "Figma", Category: CatProduct, Patterns: []string{`figma`}},
	{Key: "jira", Label: "Jira", Category: CatProduct, Patterns: []string{`jira`}},

	// Support
	{Key: "zendesk", Label: "Zendesk", Category: CatSupport, Patterns: []string{`zendesk`}},
	{Key: "intercom", Label: "Intercom", Category: CatSupport, Patterns: []string{`intercom`}},
	{Key: "freshdesk", Label: "Freshdesk", Category: CatSupport, Patterns: []string{`freshdesk`}},
	{Key: "gainsight", Label: "Gainsight", Category: CatSupport, Patterns: []string{`gainsight`}},

	// Data and BI
	{Key: "snowflake", Label: "Snowflake", Category: CatData, Patterns: []string{`snowflake`}},
	{Key: "databricks", Label: "Databricks", Category: CatData, Patterns: []string{`databricks`}},
	{Key: "bigquery", Label: "BigQuery", Category: CatData, Patterns: []string{`bigquery`}},
	{Key: "redshift", Label: "Redshift", Category: CatData, Patterns: []string{`redshift`}},
	{Key: "dbt", Label: "dbt", Category: CatData, Patterns: []string{`dbt`}},
	{Key: "airflow", Label: "Airflow", Category: CatData, Patterns: []string{`airflow`}},
	{Key: "dagster", Label: "Dagster", Category: CatData, Patterns: []string{`dagster`}},
	{Key: "fivetran", Label: "Fivetran", Category: CatData, Patterns: []string{`fivetran`}},
	{Key: "airbyte", Label: "Airbyte", Category: CatData, Patterns: []string{`airbyte`}},
	{Key: "kafka", Label: "Kafka", Category: CatData, Patterns: []string{`kafka`}},
	{Key: "spark", Label: "Spark", Category: CatData, Patterns: []string{`Apache Spark`, `PySpark`, `Spark`}, CaseSensitive: true},
	{Key: "flink", Label: "Flink", Category: CatData, Patterns: []string{`flink`}},
	{Key: "clickhouse", Label: "ClickHouse", Category: CatData, Patterns: []string{`clickhouse`}},
	{Key: "hightouch", Label: "Hightouch", Category: CatData, Patterns: []string{`hightouch`}},
	{Key: "census", Label: "Census", Category: CatData, Patterns: []string{`getcensus`, `census \(reverse`}},
	{Key: "looker", Label: "Looker", Category: CatBI, Patterns: []string{`looker`}},
	{Key: "tableau", Label: "Tableau", Category: CatBI, Patterns: []string{`tableau`}},
	{Key: "powerbi", Label: "Power BI", Category: CatBI, Patterns: []string{`power ?bi`}},
	{Key: "metabase", Label: "Metabase", Category: CatBI, Patterns: []string{`metabase`}},
	{Key: "mode", Label: "Mode Analytics", Category: CatBI, Patterns: []string{`mode analytics`}},
	{Key: "sigma", Label: "Sigma Computing", Category: CatBI, Patterns: []string{`sigma computing`}},

	// Cloud and DevOps
	{Key: "aws", Label: "AWS", Category: CatCloud, Patterns: []string{`aws`, `amazon web services`}},
	{Key: "gcp", Label: "Google Cloud", Category: CatCloud, Patterns: []string{`gcp`, `google cloud`}},
	{Key: "azure", Label: "Azure", Category: CatCloud, Patterns: []string{`azure`}},
	{Key: "cloudflare", Label: "Cloudflare", Category: CatCloud, Patterns: []string{`cloudflare`}},
	{Key: "vercel", Label: "Vercel", Category: CatCloud, Patterns: []string{`vercel`}},
	{Key: "kubernetes", Label: "Kubernetes", Category: CatDevOps, Patterns: []string{`kubernetes`, `k8s`}},
	{Key: "docker", Label: "Docker", Category: CatDevOps, Patterns: []string{`docker`}},
	{Key: "terraform", Label: "Terraform", Category: CatDevOps, Patterns: []string{`terraform`}},
	{Key: "pulumi", Label: "Pulumi", Category: CatDevOps, Patterns: []string{`pulumi`}},
	{Key: "ansible", Label: "Ansible", Category: CatDevOps, Patterns: []string{`ansible`}},
	{Key: "datadog", Label: "Datadog", Category: CatDevOps, Patterns: []string{`datadog`}},
	{Key: "new-relic", Label: "New Relic", Category: CatDevOps, Patterns: []string{`new relic`}},
	{Key: "grafana", Label: "Grafana", Category: CatDevOps, Patterns: []string{`grafana`}},
	{Key: "prometheus", Label: "Prometheus", Category: CatDevOps, Patterns: []string{`prometheus`}},
	{Key: "sentry", Label: "Sentry", Category: CatDevOps, Patterns: []string{`sentry`}},
	{Key: "pagerduty", Label: "PagerDuty", Category: CatDevOps, Patterns: []string{`pagerduty`}},
	{Key: "github-actions", Label: "GitHub Actions", Category: CatDevOps, Patterns: []string{`github actions`}},
	{Key: "gitlab", Label: "GitLab", Category: CatDevOps, Patterns: []string{`gitlab`}},
	{Key: "argocd", Label: "Argo CD", Category: CatDevOps, Patterns: []string{`argo ?cd`}},
	{Key: "istio", Label: "Istio", Category: CatDevOps, Patterns: []string{`istio`}},

	// Databases
	{Key: "postgres", Label: "PostgreSQL", Category: CatDatabase, Patterns: []string{`postgres(ql)?`}},
	{Key: "mysql", Label: "MySQL", Category: CatDatabase, Patterns: []string{`mysql`}},
	{Key: "mongodb", Label: "MongoDB", Category: CatDatabase, Patterns: []string{`mongo(db)?`}},
	{Key: "redis", Label: "Redis", Category: CatDatabase, Patterns: []string{`redis`}},
	{Key: "elasticsearch", Label: "Elasticsearch", Category: CatDatabase, Patterns: []string{`elastic ?search`, `opensearch`}},
	{Key: "dynamodb", Label: "DynamoDB", Category: CatDatabase, Patterns: []string{`dynamodb`}},
	{Key: "cassandra", Label: "Cassandra", Category: CatDatabase, Patterns: []string{`cassandra`}},
	{Key: "supabase", Label: "Supabase", Category: CatDatabase, Patterns: []string{`supabase`}},

	// Languages and frameworks
	{Key: "golang", Label: "Go", Category: CatLanguage, CaseSensitive: true, Patterns: []string{
		`[Gg]olang`, `Go/[A-Za-z]+`, `[A-Za-z]+/Go`,
		`(?:Python|Java|Rust|Kotlin|TypeScript|Ruby|Scala|C\+\+|Node\.js),? (?:and |or )?Go`,
		`Go,? (?:and |or )?(?:Python|Java|Rust|Kotlin|TypeScript|Ruby|Scala|C\+\+)`,
		`(?:written|built|code|coding|programming|services|experience) in Go`,
		`Go (?:developer|engineer|services|microservices|backend)`,
	}},
	{Key: "rust", Label: "Rust", Category: CatLanguage, Patterns: []string{`Rust`}, CaseSensitive: true},
	{Key: "python", Label: "Python", Category: CatLanguage, Patterns: []string{`python`}},
	{Key: "java", Label: "Java", Category: CatLanguage, Patterns: []string{`java`}},
	{Key: "kotlin", Label: "Kotlin", Category: CatLanguage, Patterns: []string{`kotlin`}},
	{Key: "scala", Label: "Scala", Category: CatLanguage, Patterns: []string{`scala`}},
	{Key: "typescript", Label: "TypeScript", Category: CatLanguage, Patterns: []string{`typescript`}},
	{Key: "ruby", Label: "Ruby", Category: CatLanguage, Patterns: []string{`ruby`, `ruby on rails`}},
	{Key: "elixir", Label: "Elixir", Category: CatLanguage, Patterns: []string{`elixir`}},
	{Key: "csharp", Label: "C#/.NET", Category: CatLanguage, Patterns: []string{`c#`, `\.net`}},
	{Key: "php", Label: "PHP", Category: CatLanguage, Patterns: []string{`php`, `laravel`}},
	{Key: "swift", Label: "Swift", Category: CatLanguage, Patterns: []string{`Swift`, `SwiftUI`}, CaseSensitive: true},
	{Key: "react", Label: "React", Category: CatFrontend, CaseSensitive: true, Patterns: []string{
		`React(?:\.js|JS)`, `[Rr]eact\.js`, `[Rr]eactjs`, `(?:with|using|in|and|or) React`,
		`React(?:/[A-Za-z]+|,| and| or| Native| hooks| Query| Router)`,
	}},
	{Key: "nextjs", Label: "Next.js", Category: CatFrontend, Patterns: []string{`next\.js`, `nextjs`}},
	{Key: "vue", Label: "Vue", Category: CatFrontend, Patterns: []string{`vue(\.js)?`}},
	{Key: "angular", Label: "Angular", Category: CatFrontend, Patterns: []string{`angular`}},
	{Key: "react-native", Label: "React Native", Category: CatFrontend, Patterns: []string{`react native`}},
	{Key: "graphql", Label: "GraphQL", Category: CatFrontend, Patterns: []string{`graphql`}},

	// AI
	{Key: "openai", Label: "OpenAI", Category: CatAI, Patterns: []string{`openai`, `gpt-?4`, `chatgpt`}},
	{Key: "anthropic", Label: "Anthropic", Category: CatAI, Patterns: []string{`anthropic`}},
	{Key: "llm", Label: "LLMs", Category: CatAI, Patterns: []string{`llms?`, `large language models?`}},
	{Key: "langchain", Label: "LangChain", Category: CatAI, Patterns: []string{`langchain`}},
	{Key: "pytorch", Label: "PyTorch", Category: CatAI, Patterns: []string{`pytorch`}},
	{Key: "tensorflow", Label: "TensorFlow", Category: CatAI, Patterns: []string{`tensorflow`}},
	{Key: "vector-db", Label: "Vector database", Category: CatAI, Patterns: []string{`pinecone`, `weaviate`, `pgvector`, `vector database`}},
	{Key: "rag", Label: "RAG", Category: CatAI, Patterns: []string{`retrieval[- ]augmented`, `(?-i:RAG)`}},

	// Security and compliance
	{Key: "soc2", Label: "SOC 2", Category: CatSecurity, Patterns: []string{`soc ?2`}},
	{Key: "iso27001", Label: "ISO 27001", Category: CatSecurity, Patterns: []string{`iso ?27001`}},
	{Key: "okta", Label: "Okta", Category: CatSecurity, Patterns: []string{`okta`}},
	{Key: "crowdstrike", Label: "CrowdStrike", Category: CatSecurity, Patterns: []string{`crowdstrike`}},
	{Key: "vanta", Label: "Vanta", Category: CatSecurity, Patterns: []string{`vanta`}},
	{Key: "drata", Label: "Drata", Category: CatSecurity, Patterns: []string{`drata`}},
	{Key: "wiz", Label: "Wiz", Category: CatSecurity, Patterns: []string{`wiz\.io`}},
	{Key: "hipaa", Label: "HIPAA", Category: CatSecurity, Patterns: []string{`hipaa`}},

	// Finance and HR systems
	{Key: "netsuite", Label: "NetSuite", Category: CatFinance, Patterns: []string{`netsuite`}},
	{Key: "sap", Label: "SAP", Category: CatFinance, Patterns: []string{`SAP`}, CaseSensitive: true},
	{Key: "quickbooks", Label: "QuickBooks", Category: CatFinance, Patterns: []string{`quickbooks`}},
	{Key: "stripe", Label: "Stripe", Category: CatFinance, Patterns: []string{`stripe`}},
	{Key: "workday", Label: "Workday", Category: CatHR, Patterns: []string{`Workday`}, CaseSensitive: true},
	{Key: "rippling", Label: "Rippling", Category: CatHR, Patterns: []string{`rippling`}},
	{Key: "greenhouse-ats", Label: "Greenhouse", Category: CatHR, Patterns: []string{`greenhouse \(ats\)`, `greenhouse ats`}},
}
