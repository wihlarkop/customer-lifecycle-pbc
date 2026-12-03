# Customer Identity & Lifecycle — Schema, Ownership and Mapping (working design)

Assignment scope: a B2B capability with one managed commercial account per organization and a closed-won vertical slice. This is working design material; only the marked slice will be implemented. Vendor names below are confined to mapping and operations documentation.

## Canonical schema v1

| Entity / value | Canonical attributes and types | Scope |
|---|---|---|
| Organization | id: UUID; name: string; primaryDomain: Domain?; industry: IndustryCode? | Slice |
| Person | id: UUID; givenName: string?; familyName: string?; email: string? | Design only |
| Affiliation | personId: UUID; organizationId: UUID; primary: bool? | Design only; multiple possible per person |
| Deal | id: UUID; organizationId: UUID; title: string?; outcome: DealOutcome | Slice |
| Lead | id: UUID; personId: UUID?; organizationId: UUID?; capturedAt: Instant?; status: LeadStatus? | Design only; unresolved references permitted |
| LifecycleAssessment | subject: Organization or Person reference; stage: RelationshipStage?; policyId: string; policyVersion: positive integer; assessedAt: Instant | Organization only in slice |
| QualificationAssessment | subject: Organization, Person or Lead reference; context: marketing or sales; result: qualified or not_qualified; assessedAt: Instant? | Design only |
| CommercialEvidence | organizationId: UUID; kind: deal_won, contract_signed or purchase_completed; occurredAt: Instant?; related canonical reference if known | Won deal only in slice |

- DealOutcome: open, won, lost. Open intentionally collapses multiple pipeline steps; inconsistent/unknown metadata is a mapping error, not an outcome.
- RelationshipStage: prospect, qualified, evaluating, customer, advocate. An explicitly empty source stage maps to no assigned stage (null), distinct from an unsupported or unreadable value, which is a mapping error and blocks lifecycle mutation.
- LeadStatus: captured, under_review, converted, closed; mappings depend on agreed source workflow definitions and must not imply qualification.
- UUIDs are opaque, PBC-owned and stable; external identifiers and source checkpoints exist only in private cross-reference/adapter metadata. Instants use UTC/RFC 3339.
- Missing attributes remain unknown; absence is not false. Customer classifications are policy-specific, and a won deal is not evidence that a contract was signed or a purchase completed.
- IndustryCode is an agreed business taxonomy, not a copied vendor picklist. Unmapped industry remains unavailable; never guess equivalence.
- The actual slice uses only Organization, Deal, organization lifecycle, won-deal evidence and the minimum relevant operational metadata. Other types show the intended capability design; no contact/lead sync or full replicated CRM is implied.

## Field-level ownership and conflict policy

| Business fact | Authoritative business function/system | Handling |
|---|---|---|
| Managed organization's name, primary domain, industry | Sales / Salesforce | Marketing observations cannot override these; preserve source values. Report deviations. |
| Managed person's name, email and sales affiliation | Sales / Salesforce | Marketing-captured names/emails are provisional before matching; no automatic overwrite or merge. |
| Lead capture, marketing qualification and engagement | Marketing / HubSpot | Preserve marketing facts independently; do not infer Sales qualification. |
| Sales qualification and sales lead status | Sales / Salesforce | Distinct from marketing qualification; future lead workflow only. |
| Deal identity, associated organization and outcome | Sales / Salesforce | Other CRM observations may reveal disagreement but cannot change commercial outcome. |
| Marketing lifecycle before customer and advocacy facts | Marketing / HubSpot | Read as observed progression under a mapped, approved policy. |
| Cross-system lifecycle policy and confirmed canonical projection | Sales and Marketing approve policy; PBC owns execution/projection | Eligible won deal promotes matching organization to customer without downgrade, only under exercise policy. Preserve later recognized stage. |
| Signed contract / completed purchase | Contract owner / billing or commerce | Not available in this slice; do not infer from won deal. |
| Identity cross-references, processing state, audit and outgoing events | PBC | Durable operational metadata; not the authoritative CRM profile or full history. |

Field-scoped conflict: if an independently resolved organization has different Industry in both systems, record divergence, retain Salesforce authority, and continue the lifecycle update if otherwise valid. Identity ambiguity, stale or invalid deal evidence, or unsupported lifecycle stage blocks the relevant write. No last-write-wins and no write-back of non-owner edits. The slice patches only the destination lifecycle property, not unrelated profile fields or contacts. Broader profile reconciliation is explicitly cut.

## Identity policy

Look up an existing scoped cross-reference first. A mapped but missing/contradictory record is an exception, not permission to rebind. Otherwise, compare the exact normalized primary DNS host from the source website and candidate company domain: lowercase, trim trailing dot, remove a single leading www. by exercise policy, parse URL host, reject invalid/missing values. Do not collapse arbitrary subdomains or use fuzzy names. Search all matching candidates within the relevant account; only one unclaimed eligible candidate can establish the link. Zero matches = unresolved, two or more = ambiguous; do not create or merge. Domain is matching evidence, not a universal unique identifier; shared domains, subsidiaries, additional domains, individual accounts and multi-account organizations are risks outside the slice.

## Salesforce mapping (vendor → canonical and canonical → vendor)

| Vendor input | Canonical output | Canonical → vendor | Loss / ambiguity / authority |
|---|---|---|---|
| Account.Id | Private identity link to Organization.id | Resolve linked record; never overwrite Id | Salesforce Account can represent a person or a different commercial relationship; restrict to one managed B2B account per org. |
| Account.Name | Organization.name | Account.Name mapping defined, no PBC write | Source authority; name alone is not identity. |
| Account.Website | Organization.primaryDomain | Unsupported as reverse URL reconstruction; no write | Drops scheme/path/query, optional www. normalization. |
| Account.Industry | Organization.industry using configured taxonomy | Explicit inverse mapping only if unique; no write | Picklist semantics may differ across deployments; unknown unavailable. |
| Contact.Id, FirstName, LastName, Email | Private link; Person fields | Resolve link and map same profile fields; no write in slice | Email can be shared/changed/missing; not an identity guarantee. |
| Contact.AccountId | Primary Affiliation through linked organization | Only a uniquely designated primary affiliation could map back; no write | Multiple affiliations cannot be represented in one AccountId. |
| Opportunity.Id, AccountId, Name | Private Deal link, Deal.organizationId, title | Resolve identifiers; map title; no write | Missing or unlinked organization blocks workflow. |
| Opportunity.IsClosed, IsWon (consistent, known metadata) | Deal.outcome | StageName requires approved reverse stage configuration; no write | Multiple open stages become open; stage labels do not define the business outcome alone. |
| Lead.Id, FirstName, LastName, Email, Company | Future Lead + provisional Person/link; organization candidate | Resolve lead/person under a future authorized lead workflow | Company is free text, not a verified organization identity; never create automatically in this slice. |
| Lead.Status, IsConverted, ConvertedAccountId, ConvertedContactId | Future mapped Lead.status and conversion links | Configured status and explicit conversion workflow; no write | IsConverted=true maps to converted (when references are valid); other statuses require configured mappings. Conversion does not prove qualification, signed contract or purchase. |
| No agreed equivalent lifecycle property | No native lifecycle assessment mapping | None | Do not manufacture a lifecycle mapping from Account.Type or an Opportunity label. |

### Salesforce outcome enum mapping

| IsClosed | IsWon | Canonical outcome |
|---|---|---|
| false | false | open |
| true | true | won |
| true | false | lost |
| false | true | Invalid mapping |
| missing/unknown | any | Read current record or reject; never assume an outcome |

Read configured stage metadata/current record if event fields are incomplete or inconsistent. A renamed/custom stage with valid authoritative outcome indicators may still map correctly. Unknown stage indicators, missing flags, and inconsistent flags must not cause writes. The reverse mapping for open is non-unique; Salesforce remains the authority for outcome and PBC does not mutate stages. In the slice, the Salesforce adapter translates canonical query IDs into vendor-side lookup requests and maps the response back, so outbound translation does not imply an unauthorized Salesforce write.

## HubSpot mapping (vendor → canonical and canonical → vendor)

| Vendor input | Canonical output | Canonical → vendor | Loss / ambiguity / authority |
|---|---|---|---|
| Company.id / hs_object_id | Private identity link to Organization.id | Resolve linked record; never overwrite ID | Raw ID confined to adapter/storage. |
| Company.name, domain, industry | Observed Organization candidate fields | Map equivalent profile fields only under future owner-approved reconciliation; no write in slice | Domain not guaranteed unique; additional domains excluded; industry uses configured taxonomy. |
| Company.lifecyclestage | Organization LifecycleAssessment | customer → customer, only for eligible forward promotion | See enum table; only this outbound property is implemented. |
| Contact.id, firstname, lastname, email | Private link; Person fields | Resolve linked record and map equivalent properties; no write in slice | Person lifecycle and company lifecycle are separate; no automatic contact updates. |
| Contact/company associations | Affiliation references | Map explicitly configured association roles if future authorized | Multiple associations and labels require preservation; do not infer from free-text company name. |
| Contact.lifecyclestage | Person lifecycle assessment and positive qualification hints where applicable | No write in slice | Same stage enum mapping; a contact classified as lead is not necessarily a Lead entity. |
| Deal.id, dealname, company association(s) | Private Deal link, title, organization reference | Resolve; map title/association only if uniquely defined, no write | Multiple possible companies or unlinked deal are ambiguous. |
| Deal.pipeline + dealstage | Observed Deal.outcome via approved per-pipeline mapping | Explicit pipeline/stage config required; no write | Internal IDs and custom stages vary; do not infer outcome from label/probability alone or override Salesforce. |
| Form submission (future) | Lead interest/capture linked to Person if resolved | No lossless reverse form submission; future lead workflow | Submission may express interest without qualification; never create a Lead solely because lifecycle = lead. |
| Custom property without shared semantics | No canonical field | None | Keep only needed, namespaced private adapter extension metadata; do not expose raw unknown properties in contracts. |

### HubSpot lifecycle enum mapping

| Default internal value | Canonical stage | Qualification/evidence | Canonical → HubSpot |
|---|---|---|---|
| subscriber | prospect | No qualification assertion | Reverse ambiguous: subscriber or lead; refuse generic write |
| lead | prospect | No qualification assertion | Reverse ambiguous; refuse generic write |
| marketingqualifiedlead | qualified | Positive marketing qualification observation | Reverse requires explicit qualification context; not implemented |
| salesqualifiedlead | qualified | Positive sales qualification claim; validate against Sales authority | Reverse requires explicit qualification context; not implemented |
| opportunity | evaluating | No independent proof of deal outcome | Not implemented outbound |
| customer | customer | Observed lifecycle classification, not contract or payment proof | Supported: customer on company only |
| evangelist | advocate | Observed advocacy, no independent payment proof | Preserve; no outbound downgrade |
| other / unconfigured custom value | Unmapped | None | Block write and record mapping exception |
| explicitly unset (empty/null) | No assigned stage | None | Initial promotion to customer permitted by exercise policy if identity and won evidence are valid |

Default lifecycle stage values/order are documented by HubSpot; actual custom stage IDs and ordering must be obtained and explicitly mapped per account in production. For the slice, use known default ordering and refuse unconfigured stages. Mapping subscriber/lead and MQL/SQL to broader stages is intentionally lossy. Qualification observations do not assert historical qualification absent other evidence. The HubSpot adapter serializes only a targeted lifecycle patch and does not clear values to infer or force a backward transition.

## Fixture-only industry mapping example

| Canonical industry | Salesforce fixture label | HubSpot fixture option |
|---|---|---|
| technology | Technology | TECHNOLOGY |
| financial_services | Financial Services | FINANCIAL_SERVICES |

The table is declared fixture configuration, not a claim about all real vendor tenants. Production uses account-specific property/picklist metadata plus approved business taxonomy. Other distinct industries remain unmapped; do not collapse them into an invented default. An inverse is allowed only with a unique approved mapping and owner authorization (not used in this slice).

## Schema governance and extensions

Version the canonical contract independently of vendor APIs. Add optional fields where backwards compatible; new enum values require consumer compatibility review (strict consumers should use a new major version or explicit capability negotiation). Breaking semantic or required-field changes require a versioned contract, migration/deprecation window and consumer contract tests. The PBC owner and Sales/Marketing data stewards approve business semantics; affected consumers review compatibility. Keep vendor-only information private and namespaced with retention/access limits, not a public extension bag. Promote an extension only when it has stable, vendor-neutral business semantics and a real cross-consumer use case with approved mappings.

## Verification targets

- Map custom/renamed Salesforce won stage using valid outcome indicators; reject inconsistent values.
- Demonstrate a lossy HubSpot mapping (subscriber and lead both map to prospect; no blind reverse).
- Unknown custom lifecycle fails closed; no vendor mutation or invented canonical stage.
- Known Customer is a no-op; Advocate preserved; lower recognized stage promoted.
- Conflicting Industry recorded without overwriting either profile; independent lifecycle transition proceeds.
- Multiple exact domain matches and conflicting existing links are explicit exceptions.

## Official references

- Salesforce: [Account](https://developer.salesforce.com/docs/platform/object-reference/references/standard-objects/object-account.html), [Contact](https://developer.salesforce.com/docs/platform/object-reference/references/standard-objects/object-contact.html), [Opportunity](https://developer.salesforce.com/docs/platform/object-reference/references/standard-objects/object-opportunity.html), [OpportunityStage](https://developer.salesforce.com/docs/platform/object-reference/references/standard-objects/object-opportunitystage.html), [Lead](https://developer.salesforce.com/docs/platform/object-reference/references/standard-objects/object-lead.html).
- HubSpot: [Companies](https://developers.hubspot.com/docs/api-reference/legacy/crm/objects/companies/guide), [Contacts](https://developers.hubspot.com/docs/api-reference/legacy/crm/objects/contacts/guide), [Deals](https://developers.hubspot.com/docs/api-reference/legacy/crm/objects/deals/guide), [Associations](https://developers.hubspot.com/docs/api-reference/legacy/crm/associations/associate-records/guide), [Pipelines](https://developers.hubspot.com/docs/api-reference/legacy/crm/pipelines/guide), [Lifecycle stages](https://knowledge.hubspot.com/records/use-lifecycle-stages).
