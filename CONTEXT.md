# Customer Identity & Lifecycle

This capability gives Sales, Marketing, and downstream teams a consistent way to identify people and organizations and understand their commercial relationships across systems. It does not replace the systems that own operational Sales or Marketing records.

## Language

**Organization**:
An identifiable business or institution that may have a commercial relationship with us.

**Person**:
An identifiable individual who may interact with us independently or on behalf of an organization.
_Avoid_: Contact as a universal synonym for a person.

**Account**:
A managed commercial relationship with an organization, not the organization itself.
_Avoid_: Account as a universal synonym for organization.

**Prospect**:
A person or organization being considered for a potential commercial relationship.

**Lead**:
An expression of potential commercial interest that requires qualification.
_Avoid_: Treating a lead as necessarily equivalent to a vendor's record type.

**Qualified**:
A determination that a lead or prospect meets stated criteria, explicitly distinguishing marketing qualification from sales qualification.
_Avoid_: Unqualified use of the word without identifying the criteria and context.

**Deal**:
A specific potential or completed commercial transaction associated with an organization.

**Won deal**:
A deal that Sales has recorded as successful; this fact does not independently establish a signed contract or completed purchase.

**Signed contract**:
A commercial agreement whose required signatures have been obtained.

**Completed purchase**:
A commercial purchase that has been completed according to the responsible business function.

**Customer**:
A person or organization classified as having an established commercial relationship under an explicitly named business policy. Sales may require a signed contract, while Marketing may include completed purchases such as paid trial upgrades; neither criterion is silently substituted for the other.
_Avoid_: Equating customer with every won deal or treating the word as a universal boolean.

**Lifecycle stage**:
A classification of progression through an agreed relationship lifecycle, under a named policy.
_Avoid_: Treating a vendor's configured stage labels as the universal vocabulary.

**Lifecycle assessment**:
A relationship stage observed or assessed under a named classification policy; the runnable projection represents only the observation that established the latest recorded stage revision, not live CRM freshness. Later same-stage observations belong in audit, not a changed snapshot.

**Affiliation**:
A person's relationship with an organization, independent of the person's identity.

**Advocate**:
A customer who actively recommends or supports the business.

**Commercial evidence**:
A fact that may support a customer classification, such as a won deal, signed contract, or completed purchase; each fact retains its own meaning.

**Approved identity link**:
A steward-authorized association of scoped records with a canonical identity; an exact domain is candidate evidence only and never authority to mutate.

**Reconciliation**:
Evaluation of current authoritative evidence in response to a notification, not proof of a particular historical transition.

## Working assumptions

The scoped B2B model assumes one managed sales account corresponds to one organization; account is not a separate canonical entity in this scope. The glossary and closed-won-to-customer rule are provisional exercise assumptions, not actual company approval. Sales and Marketing business owners must approve eligibility and stage semantics before production. For the exercise, a current eligible won deal may promote an approved linked company in the marketing lifecycle; it does not establish contract signature, completed purchase or advocacy. Marketing owns lifecycle observations and manual overrides. One configured pair of CRM tenants is in scope.
