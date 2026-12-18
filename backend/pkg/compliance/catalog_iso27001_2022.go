// Copyright (c) 2026 OpenDefender Contributors
// SPDX-License-Identifier: AGPL-3.0-only
// This program is free software: you can redistribute it and/or modify it under
// the terms of the GNU Affero General Public License v3.0 (see LICENSE).

package compliance

// ISO/IEC 27001:2022 Annex A — 93 controls across 4 themes (Organizational, People,
// Physical, Technological). ISO/IEC 27001 is © ISO.
//
// Content posture: D-145, option B (#1479). Each row ships the Annex A reference
// code, the published control title and one sentence of our own (25 words or
// fewer) stating the purpose of the control or the outcome an auditor expects to
// see. Written to the D-145 rule from the controls' intent, without a licensed
// copy: the six-word check against the source has not been run, so the catalogue
// stays unreviewed. An auditor works from their own copy of the standard.
//
// Review status: see Catalog.Review in the register call below. This header makes no review claim.

func init() {
	register(Catalog{
		Key:         "iso27001-2022",
		Name:        "ISO/IEC 27001",
		Version:     "2022",
		Description: "Information security management system (ISMS) — Annex A reference controls.",
		Available:   true,
		Review:      Review{Status: ReviewUnreviewed},
		Controls:    iso27001_2022Controls,
	})
}

const iso27001Source = "ISO/IEC 27001:2022, Annexe A, "

var iso27001_2022Controls = []CatalogControl{
	// --- A.5 Organizational controls (37) ---
	{"A.5.1", "Policies for information security", "Gives staff clear, management-backed direction on security through a top-level policy and subject policies that stay current and are known to those concerned.", iso27001Source + "A.5.1"},
	{"A.5.2", "Information security roles and responsibilities", "Everyone knows who is accountable for each part of security, so no protective task is left without an owner.", iso27001Source + "A.5.2"},
	{"A.5.3", "Segregation of duties", "Lowers the risk of fraud, error and bypassed controls by ensuring no single person can carry out and conceal incompatible tasks alone.", iso27001Source + "A.5.3"},
	{"A.5.4", "Management responsibilities", "Auditors expect evidence, such as team briefings and follow-up of breaches, that managers make security a visible expectation for the people they lead.", iso27001Source + "A.5.4"},
	{"A.5.5", "Contact with authorities", "Keeps open, named channels to regulators, law enforcement and supervisory bodies so incidents and legal matters reach the right authority quickly.", iso27001Source + "A.5.5"},
	{"A.5.6", "Contact with special interest groups", "Keeps security staff informed of emerging threats and good practice through ongoing participation in specialist communities, industry forums and professional bodies.", iso27001Source + "A.5.6"},
	{"A.5.7", "Threat intelligence", "Turns gathered knowledge about current and emerging threats into insight the organization actually uses to adjust its defenses.", iso27001Source + "A.5.7"},
	{"A.5.8", "Information security in project management", "Security risks and needs are considered at every stage of every project, so new initiatives do not introduce unmanaged exposure.", iso27001Source + "A.5.8"},
	{"A.5.9", "Inventory of information and other associated assets", "Gives the organization a current, complete picture of what information and supporting assets it holds and who is responsible for each.", iso27001Source + "A.5.9"},
	{"A.5.10", "Acceptable use of information and other associated assets", "Staff and third parties know what they may and may not do with information and related assets, and how each must be handled.", iso27001Source + "A.5.10"},
	{"A.5.11", "Return of assets", "Ensures equipment, data and access tokens come back whenever an employee's, contractor's or partner's relationship ends or changes, leaving nothing in uncontrolled hands.", iso27001Source + "A.5.11"},
	{"A.5.12", "Classification of information", "Lets the organization apply protection proportionate to each item of information's sensitivity, value, and legal or stakeholder expectations.", iso27001Source + "A.5.12"},
	{"A.5.13", "Labelling of information", "Makes each item's classification visible to people and systems, so handling rules can be applied correctly wherever the information goes.", iso27001Source + "A.5.13"},
	{"A.5.14", "Information transfer", "Information stays protected whenever it moves, whether between internal teams or to outside parties, by any channel or medium.", iso27001Source + "A.5.14"},
	{"A.5.15", "Access control", "Only authorized people and systems can reach information and assets, physically or logically, according to documented business and security needs.", iso27001Source + "A.5.15"},
	{"A.5.16", "Identity management", "Each person and system has one traceable identity, created, changed and retired under control, so access can be attributed and governed.", iso27001Source + "A.5.16"},
	{"A.5.17", "Authentication information", "Leaked or weak credentials are a leading route into systems, so secrets follow a controlled lifecycle and their holders know how to guard them.", iso27001Source + "A.5.17"},
	{"A.5.18", "Access rights", "Forgotten permissions let leavers and movers reach data they should not, which periodic access reviews and approval records show is prevented.", iso27001Source + "A.5.18"},
	{"A.5.19", "Information security in supplier relationships", "Security risks arising from depending on suppliers' products and services are understood and kept under control throughout each relationship.", iso27001Source + "A.5.19"},
	{"A.5.20", "Addressing information security within supplier agreements", "Each supplier contract sets out the security obligations that fit the nature of that relationship, so expectations are enforceable.", iso27001Source + "A.5.20"},
	{"A.5.21", "Managing information security in the ICT supply chain", "Security weaknesses introduced through the technology supply chain, including suppliers' own subcontractors and components, are identified and controlled.", iso27001Source + "A.5.21"},
	{"A.5.22", "Monitoring, review and change management of supplier services", "Suppliers' security practices and service quality are tracked over time, and changes they make are assessed before they create risk.", iso27001Source + "A.5.22"},
	{"A.5.23", "Information security for use of cloud services", "Cloud services are adopted, operated and eventually left in a way that keeps the organization's security requirements satisfied at every stage.", iso27001Source + "A.5.23"},
	{"A.5.24", "Information security incident management planning and preparation", "The organization is ready before an incident occurs, with agreed processes, assigned roles and communication paths for a fast, coordinated response.", iso27001Source + "A.5.24"},
	{"A.5.25", "Assessment and decision on information security events", "Security events are triaged consistently so that genuine incidents are recognized early and routed to the response process.", iso27001Source + "A.5.25"},
	{"A.5.26", "Response to information security incidents", "Incidents are handled through a known, written playbook, giving a consistent and controlled response rather than improvisation.", iso27001Source + "A.5.26"},
	{"A.5.27", "Learning from information security incidents", "Lessons drawn from past incidents feed back into controls, reducing the likelihood or impact of similar incidents in future.", iso27001Source + "A.5.27"},
	{"A.5.28", "Collection of evidence", "Evidence about security events is gathered and kept in a way that would stand up in disciplinary or legal proceedings.", iso27001Source + "A.5.28"},
	{"A.5.29", "Information security during disruption", "Security protections remain effective when the organization faces a crisis or disruption, not just during normal operations.", iso27001Source + "A.5.29"},
	{"A.5.30", "ICT readiness for business continuity", "Technology services can be restored within the timescales the business needs when continuity plans are invoked, and this is proven by testing.", iso27001Source + "A.5.30"},
	{"A.5.31", "Legal, statutory, regulatory and contractual requirements", "The organization knows which laws, regulations and contracts impose security obligations on it, and tracks how it meets them as they change.", iso27001Source + "A.5.31"},
	{"A.5.32", "Intellectual property rights", "Intellectual property, the organization's own and third parties' such as licensed software, is respected and protected through defined handling and usage procedures.", iso27001Source + "A.5.32"},
	{"A.5.33", "Protection of records", "Business and legal records stay complete, authentic and available for as long as required, safe from tampering, loss or improper disclosure.", iso27001Source + "A.5.33"},
	{"A.5.34", "Privacy and protection of PII", "Personal data is handled in line with applicable privacy laws, regulations and contracts, and the organization can demonstrate that it is.", iso27001Source + "A.5.34"},
	{"A.5.35", "Independent review of information security", "An impartial party periodically confirms that the organization's security arrangements remain suitable and effective, including after major changes.", iso27001Source + "A.5.35"},
	{"A.5.36", "Compliance with policies, rules and standards for information security", "Management can show that day-to-day practice matches the organization's own security policies and standards, with gaps found and corrected.", iso27001Source + "A.5.36"},
	{"A.5.37", "Documented operating procedures", "Staff who run information processing facilities have written, accessible instructions, so operations are performed correctly and consistently.", iso27001Source + "A.5.37"},

	// --- A.6 People controls (8) ---
	{"A.6.1", "Screening", "An insider with an undisclosed history of fraud or misconduct can do serious harm, so trust in sensitive roles rests on verified backgrounds.", iso27001Source + "A.6.1"},
	{"A.6.2", "Terms and conditions of employment", "A security breach by an employee or contractor is hard to act on unless their signed contract already spelled out what was expected.", iso27001Source + "A.6.2"},
	{"A.6.3", "Information security awareness, education and training", "Personnel understand the threats relevant to their work and their own security duties, through learning that is refreshed as things change.", iso27001Source + "A.6.3"},
	{"A.6.4", "Disciplinary process", "Provides a known, fair consequence for breaching security rules, which deters violations and lets the organization act consistently when they occur.", iso27001Source + "A.6.4"},
	{"A.6.5", "Responsibilities after termination or change of employment", "Former staff can still leak what they learned, so exit and transfer paperwork gives the organization grounds to act on lasting confidentiality duties.", iso27001Source + "A.6.5"},
	{"A.6.6", "Confidentiality or non-disclosure agreements", "Without signed, current non-disclosure terms, a leak by an insider or partner may leave the organization with no legal remedy.", iso27001Source + "A.6.6"},
	{"A.6.7", "Remote working", "Information stays protected when staff work from home or elsewhere off-site, with safeguards matched to the risks of those locations.", iso27001Source + "A.6.7"},
	{"A.6.8", "Information security event reporting", "Many breaches are first noticed by an employee, so a well-publicized reporting route and its log of submissions turn that observation into early warning.", iso27001Source + "A.6.8"},

	// --- A.7 Physical controls (14) ---
	{"A.7.1", "Physical security perimeters", "Sensitive information and equipment sit inside clearly defined physical boundaries that keep unauthorized people out.", iso27001Source + "A.7.1"},
	{"A.7.2", "Physical entry", "Only authorized people get into secure areas, because every way in is controlled.", iso27001Source + "A.7.2"},
	{"A.7.3", "Securing offices, rooms and facilities", "Offices, rooms and facilities are physically protected in a way that matches the sensitivity of what they contain.", iso27001Source + "A.7.3"},
	{"A.7.4", "Physical security monitoring", "Unauthorized physical access to premises is detected quickly, through surveillance, alarms or guards, rather than discovered after damage is done.", iso27001Source + "A.7.4"},
	{"A.7.5", "Protecting against physical and environmental threats", "Facilities withstand fire, flood, earthquake, unrest and similar hazards, so physical events do not cause unacceptable loss of information or service.", iso27001Source + "A.7.5"},
	{"A.7.6", "Working in secure areas", "People working inside secure areas follow specific rules that prevent the area's protection from being undermined by careless or deliberate behavior.", iso27001Source + "A.7.6"},
	{"A.7.7", "Clear desk and clear screen", "Unattended desks and screens do not expose sensitive papers, media or open sessions to people passing by.", iso27001Source + "A.7.7"},
	{"A.7.8", "Equipment siting and protection", "Equipment left where it can be overlooked, flooded or tampered with faces avoidable harm, so its placement becomes a deliberate security choice.", iso27001Source + "A.7.8"},
	{"A.7.9", "Security of assets off-premises", "Laptops, phones and other organizational assets used away from the premises stay protected against theft, loss and tampering.", iso27001Source + "A.7.9"},
	{"A.7.10", "Storage media", "Removable and other storage media are controlled throughout their life, so the data they carry is never left exposed.", iso27001Source + "A.7.10"},
	{"A.7.11", "Supporting utilities", "Power, cooling and other utilities are resilient enough that their failure does not interrupt information processing.", iso27001Source + "A.7.11"},
	{"A.7.12", "Cabling security", "An exposed cable run can be tapped or cut with little effort, so auditors expect to see cabling routed and enclosed accordingly.", iso27001Source + "A.7.12"},
	{"A.7.13", "Equipment maintenance", "Equipment stays dependable and secure through correct, controlled maintenance, so faults or servicing do not compromise the information it handles.", iso27001Source + "A.7.13"},
	{"A.7.14", "Secure disposal or re-use of equipment", "No sensitive data or licensed software survives on equipment when it is reused or discarded, and this is confirmed before release.", iso27001Source + "A.7.14"},

	// --- A.8 Technological controls (34) ---
	{"A.8.1", "User endpoint devices", "User devices do not become a weak point: laptops and phones are configured, encrypted and governed according to the information they handle.", iso27001Source + "A.8.1"},
	{"A.8.2", "Privileged access rights", "Powerful administrative access is granted sparingly, tightly governed and traceable, limiting the damage a misused or compromised account could cause.", iso27001Source + "A.8.2"},
	{"A.8.3", "Information access restriction", "Users and systems can reach only the information they are entitled to, as set by the organization's access rules.", iso27001Source + "A.8.3"},
	{"A.8.4", "Access to source code", "Code repositories, build tooling and shared libraries are shielded from unauthorized viewing or tampering, preserving the integrity of what ships.", iso27001Source + "A.8.4"},
	{"A.8.5", "Secure authentication", "Sign-in mechanisms are as strong as the sensitivity of the systems behind them demands, making impersonation through stolen or guessed credentials difficult.", iso27001Source + "A.8.5"},
	{"A.8.6", "Capacity management", "Systems have enough processing, storage and network capacity for current and foreseeable demand, avoiding outages caused by exhaustion.", iso27001Source + "A.8.6"},
	{"A.8.7", "Protection against malware", "Malicious software is kept out or caught quickly, with technical defenses reinforced by users who recognize how infections start.", iso27001Source + "A.8.7"},
	{"A.8.8", "Management of technical vulnerabilities", "Attackers find few exploitable weaknesses because vulnerabilities in the organization's technology are tracked and remediated according to their risk.", iso27001Source + "A.8.8"},
	{"A.8.9", "Configuration management", "Systems run in approved, secure configurations, and unauthorized or drifting settings are noticed and corrected.", iso27001Source + "A.8.9"},
	{"A.8.10", "Information deletion", "Information is not kept longer than needed, reducing what could leak or be misused once it has served its purpose.", iso27001Source + "A.8.10"},
	{"A.8.11", "Data masking", "Sensitive data, especially personal data, is shown only in obscured form to those who do not need to see it in full.", iso27001Source + "A.8.11"},
	{"A.8.12", "Data leakage prevention", "Sensitive information is not leaked or exfiltrated, whether accidentally or deliberately, through networks, devices or applications.", iso27001Source + "A.8.12"},
	{"A.8.13", "Information backup", "Data, software and systems can be restored after loss or corruption, because backups exist and restoring from them is proven.", iso27001Source + "A.8.13"},
	{"A.8.14", "Redundancy of information processing facilities", "A single hardware or site failure should not take critical services down, which duplicated components and tested failover demonstrate.", iso27001Source + "A.8.14"},
	{"A.8.15", "Logging", "A reliable, tamper-resistant record of system and user activity exists, so events can be investigated and suspicious behavior noticed.", iso27001Source + "A.8.15"},
	{"A.8.16", "Monitoring activities", "Unusual behavior across the estate is spotted and investigated early, so potential incidents are contained before they cause harm.", iso27001Source + "A.8.16"},
	{"A.8.17", "Clock synchronization", "Timestamps across systems agree with one trusted time source, making logs consistent and reliable as evidence.", iso27001Source + "A.8.17"},
	{"A.8.18", "Use of privileged utility programs", "Utilities that sidestep built-in safeguards are an attacker's shortcut, so their presence is minimized and every use leaves an accountable trace.", iso27001Source + "A.8.18"},
	{"A.8.19", "Installation of software on operational systems", "Software reaches live systems only through controlled installation, protecting their integrity from unvetted or unauthorized programs.", iso27001Source + "A.8.19"},
	{"A.8.20", "Networks security", "Network gear with default settings or no clear owner is a common entry point, so auditors look for hardened configurations and accountable network administration.", iso27001Source + "A.8.20"},
	{"A.8.21", "Security of network services", "Network services, in-house or bought, come with defined security features and service levels that are verified in practice.", iso27001Source + "A.8.21"},
	{"A.8.22", "Segregation of networks", "Flat networks let an intruder move from a single foothold to critical systems, so zoning and the rules between zones are reviewed as evidence.", iso27001Source + "A.8.22"},
	{"A.8.23", "Web filtering", "Users are kept away from harmful or inappropriate websites, cutting exposure to malware delivered through web browsing.", iso27001Source + "A.8.23"},
	{"A.8.24", "Use of cryptography", "Encryption is applied deliberately and correctly, with keys managed securely, so cryptography actually delivers the protection expected of it.", iso27001Source + "A.8.24"},
	{"A.8.25", "Secure development life cycle", "Software and systems are built securely from the outset, with security embedded throughout the development process.", iso27001Source + "A.8.25"},
	{"A.8.26", "Application security requirements", "Retrofitting security after an application is built or bought is costly and often incomplete, so its security needs are settled up front.", iso27001Source + "A.8.26"},
	{"A.8.27", "Secure system architecture and engineering principles", "Systems are designed using sound, recorded security engineering principles, so protection is built into the architecture rather than added later.", iso27001Source + "A.8.27"},
	{"A.8.28", "Secure coding", "Code written in-house resists common vulnerabilities because developers follow recognized secure coding practices.", iso27001Source + "A.8.28"},
	{"A.8.29", "Security testing in development and acceptance", "Security flaws are caught before release because security checks are built into the build and sign-off stages.", iso27001Source + "A.8.29"},
	{"A.8.30", "Outsourced development", "Software built by outside parties meets the same security expectations as in-house work, with the organization keeping oversight throughout.", iso27001Source + "A.8.30"},
	{"A.8.31", "Separation of development, test and production environments", "Changes and testing cannot accidentally or deliberately harm live systems or data, because development, testing and production are kept apart.", iso27001Source + "A.8.31"},
	{"A.8.32", "Change management", "Changes to systems and facilities are controlled so they do not introduce security weaknesses or unplanned disruption.", iso27001Source + "A.8.32"},
	{"A.8.33", "Test information", "Copying live customer data into test environments is a frequent source of leaks, so auditors check what test data contains and who can reach it.", iso27001Source + "A.8.33"},
	{"A.8.34", "Protection of information systems during audit testing", "Audits should not become incidents themselves, so intrusive testing of live systems runs only within a scope and schedule its owners signed off.", iso27001Source + "A.8.34"},
}
