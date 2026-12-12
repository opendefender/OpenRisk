// Copyright (c) 2026 OpenDefender Contributors
// SPDX-License-Identifier: AGPL-3.0-only
// This program is free software: you can redistribute it and/or modify it under
// the terms of the GNU Affero General Public License v3.0 (see LICENSE).

package compliance

// SOC 2 — the AICPA Trust Services Criteria (TSC, 2017 with 2022 revised points
// of focus): the Common Criteria (CC1–CC9, which every SOC 2 engagement covers)
// plus the criteria for the Availability, Confidentiality, Processing Integrity
// and Privacy categories. The TSC are © AICPA; CC1–CC5 restate the COSO 2013
// principles (© COSO).
//
// Content posture: D-145, option B (#1479). Each row ships the AICPA criterion
// number, a short title of our own and one sentence of our own (25 words or
// fewer) stating the outcome an auditor expects to see. No criterion's sentence
// is reproduced. The rows were rewritten from the criteria's intent without a
// licensed copy, so the D-145 six-word check against the source has not been run.
//
// Review status: see Catalog.Review in the register call below. This header makes no review claim.

func init() {
	register(Catalog{
		Key:         "soc2-tsc",
		Name:        "SOC 2 (Trust Services Criteria)",
		Version:     "2017 (rev. 2022)",
		Description: "AICPA Trust Services Criteria — Common Criteria (CC1–CC9) plus Availability, Confidentiality, Processing Integrity and Privacy.",
		Available:   true,
		Review:      Review{Status: ReviewUnreviewed},
		Controls:    soc2TSCControls,
	})
}

const soc2Source = "AICPA TSC 2017, "

var soc2TSCControls = []CatalogControl{
	// --- CC1 Control Environment ---
	{"CC1.1", "Commitment to Integrity and Ethical Values", "Leadership sets the tone that honest, ethical behavior is expected, backed by a code of conduct staff acknowledge and breaches that have consequences.", soc2Source + "CC1.1"},
	{"CC1.2", "Board Independence and Oversight", "Directors oversee internal control from a position independent of the management they supervise, giving an objective check on how controls perform.", soc2Source + "CC1.2"},
	{"CC1.3", "Structures, Reporting Lines, Authorities", "Clear organization charts, lines of reporting and delegated authority let everyone know who decides what, under the board's supervision.", soc2Source + "CC1.3"},
	{"CC1.4", "Commitment to Competence", "Staff in control-relevant roles have the skills they need, supported by hiring standards, training and succession planning.", soc2Source + "CC1.4"},
	{"CC1.5", "Accountability", "People answer for the control duties assigned to them, through performance measures, incentives and corrective action.", soc2Source + "CC1.5"},

	// --- CC2 Communication and Information ---
	{"CC2.1", "Quality Information", "Controls rely on information that is relevant, accurate and timely, drawn from trustworthy internal and external sources.", soc2Source + "CC2.1"},
	{"CC2.2", "Internal Communication", "Everyone inside the organization understands their control duties and the security commitments made, and has a channel, including anonymous ones, to raise concerns.", soc2Source + "CC2.2"},
	{"CC2.3", "External Communication", "Customers, regulators, suppliers and other outsiders receive, and can send, the information that affects how controls work.", soc2Source + "CC2.3"},

	// --- CC3 Risk Assessment ---
	{"CC3.1", "Specify Objectives", "Risk assessment has a firm anchor: business, reporting and compliance goals are written down precisely, so threats to them can be pinpointed.", soc2Source + "CC3.1"},
	{"CC3.2", "Identify and Analyze Risk", "A current, organization-wide risk register exists, with each risk rated and a treatment decision recorded, covering vendors and business partners too.", soc2Source + "CC3.2"},
	{"CC3.3", "Consider Fraud", "Risk assessment explicitly weighs how fraud could occur, including pressures, opportunities and management override of controls.", soc2Source + "CC3.3"},
	{"CC3.4", "Identify and Assess Change", "Shifts in the business, its environment, leadership or technology are spotted early and their effect on controls is evaluated.", soc2Source + "CC3.4"},

	// --- CC4 Monitoring Activities ---
	{"CC4.1", "Evaluate Controls", "Control health is known rather than assumed, because continuous checks and independent periodic reviews show where controls exist and operate as designed.", soc2Source + "CC4.1"},
	{"CC4.2", "Communicate Deficiencies", "Control weaknesses are escalated quickly to whoever must remedy them, up to executives and directors when serious, and their correction is followed through.", soc2Source + "CC4.2"},

	// --- CC5 Control Activities ---
	{"CC5.1", "Select and Develop Controls", "Each significant risk is matched with control activities, manual and automated, chosen so the residual exposure falls within the organization's tolerance.", soc2Source + "CC5.1"},
	{"CC5.2", "Technology Controls", "Technology itself is governed by general IT controls over infrastructure, security and acquisition, so automated processing can be relied on.", soc2Source + "CC5.2"},
	{"CC5.3", "Deploy Through Policies", "Controls work in daily practice, not only on paper, with documented policies, named owners and periodic reassessment of whether procedures still fit.", soc2Source + "CC5.3"},

	// --- CC6 Logical and Physical Access Controls ---
	{"CC6.1", "Logical Access Security", "Systems and data are shielded from unauthorized logical access by layered measures such as identity infrastructure, network segmentation, encryption and access architecture.", soc2Source + "CC6.1"},
	{"CC6.2", "Registration and Authorization", "No account exists without an approved request, and credentials of departed or unneeded users are promptly withdrawn.", soc2Source + "CC6.2"},
	{"CC6.3", "Manage Access Rights", "Each user's access reflects their current job, with least privilege and separation of duties, and changes are approved and recorded.", soc2Source + "CC6.3"},
	{"CC6.4", "Restrict Physical Access", "Only approved personnel can physically reach server rooms, stored backups and similar sensitive sites, and that access is reviewed and revoked when unneeded.", soc2Source + "CC6.4"},
	{"CC6.5", "Dispose of Assets", "Data cannot be recovered from hardware or media once it is retired, because disposal is controlled and verified.", soc2Source + "CC6.5"},
	{"CC6.6", "Protect Against External Threats", "Connections arriving from beyond the system's perimeter are restricted and protected, keeping out intruders who come in over external networks.", soc2Source + "CC6.6"},
	{"CC6.7", "Restrict Transmission and Movement", "Data in transit or on removable media goes only to authorized recipients and is protected, typically by encryption, along the way.", soc2Source + "CC6.7"},
	{"CC6.8", "Prevent Unauthorized Software", "Unapproved or malicious software cannot easily run on systems, through installation controls, change detection and anti-malware tools.", soc2Source + "CC6.8"},

	// --- CC7 System Operations ---
	{"CC7.1", "Detect Configuration Changes and Vulnerabilities", "Configuration drift and newly disclosed vulnerabilities are caught through continuous scanning and monitoring before they can be exploited.", soc2Source + "CC7.1"},
	{"CC7.2", "Monitor for Anomalies", "Signs of attack, failure or error in system components are noticed quickly and triaged, so real security events are not missed.", soc2Source + "CC7.2"},
	{"CC7.3", "Evaluate Security Events", "A defined triage step separates noise from genuine incidents, so actual or potential harm triggers the response process without delay.", soc2Source + "CC7.3"},
	{"CC7.4", "Respond to Incidents", "When an incident occurs, a rehearsed response program limits the damage, fixes the cause and keeps affected parties informed.", soc2Source + "CC7.4"},
	{"CC7.5", "Recover from Incidents", "After an incident, normal operations are restored and the organization emerges stronger, having learned from what happened.", soc2Source + "CC7.5"},

	// --- CC8 Change Management ---
	{"CC8.1", "Manage Changes", "Every change to infrastructure, data, software or procedures follows a controlled path from approval through testing to release, preventing unintended impact.", soc2Source + "CC8.1"},

	// --- CC9 Risk Mitigation ---
	{"CC9.1", "Mitigate Business Disruption Risk", "The business can absorb disruptions because risks of interruption are foreseen and countered with continuity and resilience measures.", soc2Source + "CC9.1"},
	{"CC9.2", "Manage Vendor and Partner Risk", "Risks introduced by suppliers and business partners are evaluated and kept under control through contracts, reviews and ongoing oversight.", soc2Source + "CC9.2"},

	// --- Availability (A1) ---
	{"A1.1", "Capacity Management", "Processing, storage and network capacity keep pace with demand, because usage is watched and expansion is planned before limits are reached.", soc2Source + "A1.1"},
	{"A1.2", "Environmental Protections and Backup", "Systems survive environmental hazards and data loss, thanks to physical safeguards, backup arrangements and recovery infrastructure deliberately put in place.", soc2Source + "A1.2"},
	{"A1.3", "Test Recovery", "Recovery plans are proven to work through regular testing, so availability commitments can actually be honored after a disruption.", soc2Source + "A1.3"},

	// --- Confidentiality (C1) ---
	{"C1.1", "Identify and Maintain Confidential Information", "Information promised to be kept confidential is recognized as such and protected for as long as commitments and requirements demand.", soc2Source + "C1.1"},
	{"C1.2", "Dispose of Confidential Information", "Confidential information is destroyed securely once its retention period ends, so it cannot linger and leak.", soc2Source + "C1.2"},

	// --- Processing Integrity (PI1) ---
	{"PI1.1", "Quality Definitions and Communication", "Users understand exactly what the system processes and to what standard, because data definitions and processing specifications are recorded and shared.", soc2Source + "PI1.1"},
	{"PI1.2", "Complete and Accurate Inputs", "Errors are stopped at the door: input validation ensures data entering the system is complete and correct before processing begins.", soc2Source + "PI1.2"},
	{"PI1.3", "Complete and Accurate Processing", "Processing produces correct results because each step is designed and controlled to keep data whole, correct and timely.", soc2Source + "PI1.3"},
	{"PI1.4", "Accurate and Timely Outputs", "Recipients get outputs they can rely on: correct, whole, delivered when expected and only to those authorized to receive them.", soc2Source + "PI1.4"},
	{"PI1.5", "Store Inputs and Outputs", "Stored inputs, in-process items and outputs stay whole, correct and unaltered for as long as retention rules require.", soc2Source + "PI1.5"},

	// --- Privacy (P1–P8) ---
	{"P1.1", "Notice of Privacy Practices", "Individuals are told, clearly and in time, how their personal information will be collected, used, kept, shared and disposed of.", soc2Source + "P1.1"},
	{"P2.1", "Choice and Consent", "Individuals know their choices over their personal data and what declining means, and their consent, explicit for sensitive data, is obtained and recorded.", soc2Source + "P2.1"},
	{"P3.1", "Collection Consistent with Objectives", "Only personal information that serves the stated privacy purposes is gathered, from lawful and fair sources.", soc2Source + "P3.1"},
	{"P4.1", "Use of Personal Information", "Personal data is put only to the purposes individuals were told about, preventing quiet repurposing for unrelated ends.", soc2Source + "P4.1"},
	{"P5.1", "Access by Data Subjects", "Individuals can find out what personal information is held about them and obtain a copy, once their identity is confirmed.", soc2Source + "P5.1"},
	{"P6.1", "Disclosure to Third Parties", "Third parties receive personal information only after the individual has explicitly agreed to that sharing beforehand.", soc2Source + "P6.1"},
	{"P7.1", "Quality of Personal Information", "Personal information kept on file stays correct, current and fit for the use it is relied on for.", soc2Source + "P7.1"},
	{"P8.1", "Monitoring and Enforcement", "Privacy commitments are enforced in practice: complaints and disputes are handled, compliance is monitored, and shortfalls are corrected.", soc2Source + "P8.1"},
}
