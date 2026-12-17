// Copyright (c) 2026 OpenDefender Contributors
// SPDX-License-Identifier: AGPL-3.0-only
// This program is free software: you can redistribute it and/or modify it under
// the terms of the GNU Affero General Public License v3.0 (see LICENSE).

package compliance

// PCI DSS v4.0 — the 12 core Requirements, grouped into 6 goals, at family level
// only (D-057). PCI DSS is © PCI SSC.
//
// Content posture: D-145, option B (#1479). Each row ships the requirement number,
// the published requirement title and one sentence of our own (25 words or fewer)
// stating the outcome a requirement family aims at. Written to the D-145 rule from
// the requirements' intent, without a licensed copy: the six-word check against
// the source has not been run, so the catalogue stays unreviewed.
// A tenant can add the detailed sub-requirements (e.g. 1.2.1) as ad-hoc controls
// on the imported framework.
//
// Review status: see Catalog.Review in the register call below. This header makes no review claim.

func init() {
	register(Catalog{
		Key:         "pci-dss-4.0",
		Name:        "PCI DSS",
		Version:     "4.0",
		Description: "Payment Card Industry Data Security Standard v4.0 — the 12 core requirements protecting cardholder data.",
		Available:   true,
		Review:      Review{Status: ReviewUnreviewed},
		Controls:    pciDSS40Controls,
	})
}

const pciDSSSource = "PCI DSS v4.0, Requirement "

var pciDSS40Controls = []CatalogControl{
	// Goal: Build and Maintain a Secure Network and Systems
	{"PCI-1", "Install and Maintain Network Security Controls", "An unfiltered path from the internet to card systems is the shortest route to a breach, so network security control rule sets are reviewed.", pciDSSSource + "1"},
	{"PCI-2", "Apply Secure Configurations to All System Components", "Systems handling card data do not run with vendor defaults or unnecessary features that attackers routinely exploit, because hardened baselines are applied.", pciDSSSource + "2"},
	// Goal: Protect Account Data
	{"PCI-3", "Protect Stored Account Data", "Stored card data is kept to the minimum needed and, where retained, is unusable to anyone who obtains it without authorization.", pciDSSSource + "3"},
	{"PCI-4", "Protect Cardholder Data with Strong Cryptography During Transmission", "Card data cannot be intercepted in readable form while it travels over open or public networks.", pciDSSSource + "4"},
	// Goal: Maintain a Vulnerability Management Program
	{"PCI-5", "Protect All Systems and Networks from Malicious Software", "Malware remains a top cause of card data theft, so anti-malware coverage, update status and staff phishing defenses are inspected.", pciDSSSource + "5"},
	{"PCI-6", "Develop and Maintain Secure Systems and Software", "In-scope software and systems are built, changed and patched so that known vulnerabilities and coding flaws do not expose card data.", pciDSSSource + "6"},
	// Goal: Implement Strong Access Control Measures
	{"PCI-7", "Restrict Access to System Components and Cardholder Data by Business Need to Know", "The fewer people who can reach card data, the smaller the damage from a misused account, which role definitions and access approvals demonstrate.", pciDSSSource + "7"},
	{"PCI-8", "Identify Users and Authenticate Access to System Components", "Every action on in-scope systems can be traced to a verified individual, through unique accounts and strong, often multi-factor, authentication.", pciDSSSource + "8"},
	{"PCI-9", "Restrict Physical Access to Cardholder Data", "Card data on paper, media or devices, and the facilities housing it, are shielded from physical theft, tampering or unauthorized viewing.", pciDSSSource + "9"},
	// Goal: Regularly Monitor and Test Networks
	{"PCI-10", "Log and Monitor All Access to System Components and Cardholder Data", "Activity involving card data and in-scope systems leaves a reliable trail that is reviewed, so misuse is detected and investigated.", pciDSSSource + "10"},
	{"PCI-11", "Test Security of Systems and Networks Regularly", "Weaknesses are found before attackers find them, through scheduled scanning, penetration tests, and intrusion and change detection.", pciDSSSource + "11"},
	// Goal: Maintain an Information Security Policy
	{"PCI-12", "Support Information Security with Organizational Policies and Programs", "Security is run as a managed program, with policies, risk assessment, awareness, staff screening, supplier oversight and incident response that protect account data.", pciDSSSource + "12"},
}
