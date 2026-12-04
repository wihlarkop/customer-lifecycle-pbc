# Canonical model, ownership and vendor mapping

Assignment scope: one configured Salesforce organization–HubSpot portal pair, a B2B capability with one managed commercial account per organization and a closed-won vertical slice. All exercised enum/field configuration is fixture-only; account-specific internal metadata is validated before real enablement. Only the marked slice is implemented; other entities and operations describe the intended capability boundary. Vendor names below are confined to mapping and operations documentation.

## Canonical schema v1

| Entity / value | Canonical attributes and types | Scope |
|---|---|---|
| Organization | id: UUID; name: string; primaryDomain: Domain?; industry: IndustryCode?; kind: business or individual (nullable if unverified) | Slice |
| Person | id: UUID; givenName: string?; familyName: string?; email: string? | Design only |
| Affiliation | personId: UUID; organizationId: UUID; primary: bool? | Design only; multiple possible per person |
| Deal | id: UUID; organizationId: UUID; title: string?; outcome: DealOutcome; kind: new_business, renewal or non_commercial (nullable if unverified) | Slice |
| Lead | id: UUID; personId: UUID?; organizationId: UUID?; capturedAt: Instant?; status: LeadStatus? | Design only; unresolved references permitted |
| LifecycleAssessment | subject: Organization or Person reference; stage: RelationshipStage? (verified observation only); policyId: string; policyVersion: positive integer; assessedAt: Instant (stageConfirmedAt for confirmed revision) | Organization only in slice |
| QualificationAssessment | subject: Organization, Person or Lead reference; context: marketing or sales; result: qualified or not_qualified; assessedAt: Instant? | Design only |
| CommercialEvidence | organizationId: UUID; kind: deal_won, contract_signed or purchase_completed; occurredAt: Instant?; related canonical reference if known | Won deal only in slice |

- DealOutcome: open, won, lost. Open intentionally collapses multiple pipeline steps; inconsistent/unknown metadata is a mapping error, not an outcome.
- RelationshipStage: prospect, qualified, evaluating, customer, advocate. Only a verified explicitly empty/null source property maps to no assigned stage; missing/omitted/unreadable or unconfigured values are errors. Default Other is recognized but outside the approved progression, so it blocks. A successful confirmed projection contains customer or advocate; absent confirmed row is not an unset observation. Stage revision, basis and stageConfirmedAt are immutable on same-stage observation; audit tracks later confirmations.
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
| Cross-system lifecycle policy and last workflow-observed projection | Sales and Marketing business owners approve policy; PBC owns execution/projection; Marketing owns source lifecycle/manual overrides | Provisional exercise policy allows eligible won deal to promote an approved linked company, no downgrade; preserve advocate. If an observation regresses below confirmed stage, block for review. Not a continuously maintained customer/advocacy record. |
| Signed contract / completed purchase | Contract owner / billing or commerce | Not available in this slice; do not infer from won deal. |
| Approved identity cross-references, processing state, frozen intent, audit and outgoing events | PBC | Stewards approve/revoke links; durable operational metadata, not authoritative CRM profile or full history. |

Field-scoped conflict (design-only profile reporting): if an independently resolved organization has different Industry in both systems, record divergence, retain Salesforce authority, and continue the lifecycle update if otherwise valid. Identity ambiguity, stale or invalid deal evidence, or unsupported lifecycle stage blocks the relevant write. No last-write-wins and no write-back of non-owner edits. The slice directly patches only the destination Company lifecycle property, not unrelated profile fields or contacts; actual portal automation may propagate effects. Industry divergence handling and broader profile reconciliation are design-only; the runnable blocking conflict is identity/mapping.

## Identity policy

An active approved cross-reference in the configured CRM pair is the only authority to mutate. The synthetic demo seeds one approved link with revision and approver; a mapped but missing, inactive or contradictory record blocks, never automatically rebind. Otherwise compare exact normalized primary DNS host: lowercase, strip trailing dot, remove a single leading www. by fixture policy, parse URL host, reject invalid/missing values; no arbitrary subdomain or fuzzy names. Candidate search is scoped to that pair. Zero matches = unresolved, two or more = ambiguous, one = approval_required. No result count authorizes a mutation: shared/vanity domains, subsidiaries, delayed search indexing and incomplete data can mislead. No auto creation/merge. Production business data stewards approve/revoke links against independent evidence, preserve immutable link revisions referenced by any possible external write. Domain is evidence, not identity. A changed/revoked link cannot redirect an outstanding write intent; unresolved intent blocks fresh mutations for the affected organization until reconciled; observation of desired target state alone is not evidence that the request is terminal. Single-pair/demo B2B assumptions deliberately exclude person accounts and multiple managed accounts.

## Salesforce mapping (vendor → canonical and canonical → vendor)

| Vendor input | Canonical output | Canonical → vendor | Loss / ambiguity / authority |
|---|---|---|---|
| Account.Id | Private identity link to Organization.id | Resolve linked record; never overwrite Id | Salesforce Account can represent a person or a different commercial relationship; restrict to one managed B2B account per org. |
| Account.Name | Organization.name | Account.Name mapping defined, no PBC write | Source authority; name alone is not identity. |
| Account.Website | Organization.primaryDomain | Unsupported as reverse URL reconstruction; no write | Drops scheme/path/query, optional www. normalization. |
| Account.Industry | Organization.industry using configured taxonomy | Explicit inverse mapping only if unique; no write | Picklist semantics may differ across deployments; unknown unavailable. |
| Account.IsPersonAccount (fixture explicit Boolean) | Organization.kind: false→business, true→individual | No write | Missing/unreadable flag blocks eligibility; actual account metadata must be validated. |
| Contact.Id, FirstName, LastName, Email | Private link; Person fields | Resolve link and map same profile fields; no write in slice | Email can be shared/changed/missing; not an identity guarantee. |
| Contact.AccountId | Primary Affiliation through linked organization | Only a uniquely designated primary affiliation could map back; no write | Multiple affiliations cannot be represented in one AccountId. |
| Opportunity.Id, AccountId, Name | Private Deal link, Deal.organizationId, title | Resolve identifiers; map title; no write | Missing or unlinked organization blocks workflow. |
| Opportunity.IsClosed, IsWon (consistent, known metadata) | Deal.outcome | StageName requires approved reverse stage configuration; no write | Multiple open stages become open; stage labels do not define the business outcome alone. |
| Opportunity.Type (fixture labels New Business / Renewal / Test) | Deal.kind: new_business / renewal / non_commercial | Explicit tenant metadata required; no write | Unmapped/missing blocks eligibility; labels fixture-only, not universal. |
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

Read configured stage metadata/current record if event fields are incomplete or inconsistent; preserve flag presence before Boolean conversion. Outcome alone is not eligibility. In the fixture Account.IsPersonAccount=false maps to Organization.kind=business, true to individual; Opportunity.Type='New Business' maps to Deal.kind=new_business, 'Renewal' to renewal, 'Test' to non_commercial. Preserve field presence, missing/unrecognized kind blocks eligibility. Canonical rule is business organization + new_business deal + won + valid association/scope. Known noneligible types skip before dispatch. This is fixture configuration, not a claim of globally defined Salesforce labels; production Sales approves account/record/deal types and exclusions. A renamed/custom stage with valid authoritative outcome indicators may still map correctly. Unknown stage indicators, missing flags, and inconsistent flags must not cause writes. The reverse mapping for open is non-unique; Salesforce remains the authority for outcome and PBC does not mutate stages. In the slice, the Salesforce adapter translates canonical query IDs into vendor-side lookup requests and maps the response back, so outbound translation does not imply an unauthorized Salesforce write.

## HubSpot mapping (vendor → canonical and canonical → vendor)

| Vendor input | Canonical output | Canonical → vendor | Loss / ambiguity / authority |
|---|---|---|---|
| Company.id / hs_object_id | Private identity link to Organization.id | Resolve linked record; never overwrite ID | Raw ID confined to adapter/storage. |
| Company.name, domain, industry | Observed Organization candidate fields (kind business only for known B2B fixture; otherwise unverified) | Map equivalent profile fields only under future owner-approved reconciliation; no write in slice | Domain not guaranteed unique; additional domains excluded; industry uses configured taxonomy. |
| Company.lifecyclestage | Organization LifecycleAssessment | customer → customer, only for eligible forward promotion | See enum table; only this outbound property is implemented. |
| Contact.id, firstname, lastname, email | Private link; Person fields | Resolve linked record and map equivalent properties; no write in slice | Person lifecycle and company lifecycle are separate; no direct PBC contact writes (portal automation may propagate). |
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
| other (recognized default) | Outside approved stage progression | None | Block with known-outside-policy reason |
| unconfigured custom value | Unmapped | None | Block with configuration/mapping exception |
| omitted / unreadable property | Unknown (not unset) | None | Block; never default to empty |
| verified explicitly unset (empty/null) | No assigned stage | None | Promotion permitted only with approved identity and eligible won evidence |

Default lifecycle stage values/order are documented by HubSpot; actual custom stage IDs and ordering must be obtained and explicitly mapped per account in production. For the slice, use explicit fixture configuration only; refuse unconfigured stages. Production must load and validate account-specific internal values, metadata and order; fail closed on unsupported or changed configuration. Mapping subscriber/lead and MQL/SQL to broader stages is intentionally lossy. Qualification observations do not assert historical qualification absent other evidence. The HubSpot adapter serializes only a targeted Company lifecycle patch and does not clear values or force a backward transition. HubSpot automation can propagate Company stage to associated contacts or invoke workflows; audit existing writers/settings and obtain Marketing sandbox approval before real writes.

## Fixture-only industry mapping example

| Canonical industry | Salesforce fixture label | HubSpot fixture option |
|---|---|---|
| technology | Technology | TECHNOLOGY |
| financial_services | Financial Services | FINANCIAL_SERVICES |

The table is declared fixture configuration, not a claim about all real vendor tenants. Production uses account-specific property/picklist metadata plus approved business taxonomy. Other distinct industries remain unmapped; do not collapse them into an invented default. An inverse is allowed only with a unique approved mapping and owner authorization (not used in this slice).

## Schema governance and extensions

Version the canonical contract independently of vendor APIs. Add optional fields where backwards compatible; new enum values require consumer compatibility review (strict consumers should use a new major version or explicit capability negotiation). Breaking semantic or required-field changes require a versioned contract, migration/deprecation window and consumer contract tests. The PBC owner and Sales/Marketing business/data stewards approve business semantics and policy eligibility before production; affected consumers review compatibility. Keep vendor-only information private and namespaced with retention/access limits, not a public extension bag. Promote an extension only when it has stable, vendor-neutral business semantics and a real cross-consumer use case with approved mappings.

## Verification targets

- Map custom/renamed Salesforce won stage using valid outcome indicators; reject inconsistent values.
- Demonstrate a lossy HubSpot mapping (subscriber and lead both map to prospect; no blind reverse).
- Unknown custom lifecycle fails closed; no vendor mutation or invented canonical stage.
- Known Customer is a no-op; Advocate preserved; lower recognized stage promoted.
- Design-only: conflicting Industry recorded without overwriting either profile; independent lifecycle may proceed.
- Multiple exact domain matches, single unapproved candidate and conflicting existing links are explicit exceptions, with zero mutation.
- Explicit fixture eligibility: business/new_business/won accepted; renewal, test or individual skipped; missing/unrecognized kind blocks.

## Official references

- Salesforce: [Account](https://developer.salesforce.com/docs/platform/object-reference/references/standard-objects/object-account.html), [Contact](https://developer.salesforce.com/docs/platform/object-reference/references/standard-objects/object-contact.html), [Opportunity](https://developer.salesforce.com/docs/platform/object-reference/references/standard-objects/object-opportunity.html), [OpportunityStage](https://developer.salesforce.com/docs/platform/object-reference/references/standard-objects/object-opportunitystage.html), [Lead](https://developer.salesforce.com/docs/platform/object-reference/references/standard-objects/object-lead.html).
- HubSpot: [Companies](https://developers.hubspot.com/docs/api-reference/legacy/crm/objects/companies/guide), [Contacts](https://developers.hubspot.com/docs/api-reference/legacy/crm/objects/contacts/guide), [Deals](https://developers.hubspot.com/docs/api-reference/legacy/crm/objects/deals/guide), [Associations](https://developers.hubspot.com/docs/api-reference/legacy/crm/associations/associate-records/guide), [Pipelines](https://developers.hubspot.com/docs/api-reference/legacy/crm/pipelines/guide), [Lifecycle stages](https://knowledge.hubspot.com/records/use-lifecycle-stages), [Lifecycle automation and associated objects](https://knowledge.hubspot.com/object-settings/manage-how-lifecycle-stages-sync-between-objects), [CRM search limits](https://developers.hubspot.com/docs/api-reference/legacy/crm/search-the-crm#limits).
