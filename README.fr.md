<div align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/brand/opendefender-risk-stacked-dark.svg" />
    <img src="docs/brand/opendefender-risk-stacked-light.svg" alt="Logo OpenDefender Risk" width="300" />
  </picture>

  # OpenDefender Risk

  **Le registre de risques open source où chaque score montre son calcul.**

  Gestion des risques et de la conformité pour les banques, microfinances et PME, auto-hébergée ou hébergée.

  [Site](https://opendefender.app/?utm_source=github&utm_medium=readme_fr) ·
  [L'installer soi-même](#démarrage-rapide-auto-hébergement) ·
  [Bêta hébergée, ouverture le 18 janvier 2027](https://risk.opendefender.app/?utm_source=github&utm_medium=readme_fr) ·
  [Discussions](https://github.com/opendefender/Risk/discussions)

  Fait partie de l'écosystème [OpenDefender](https://github.com/opendefender). Anciennement OpenRisk.

  [![Licence : AGPL v3 + commerciale](https://img.shields.io/badge/license-AGPL%20v3%20%2B%20Commercial-blue.svg)](LICENSING.md)
  [![Dernière version](https://img.shields.io/github/v/release/opendefender/Risk?include_prereleases)](https://github.com/opendefender/Risk/releases)
  [![CI](https://github.com/opendefender/Risk/workflows/CI%20Pipeline/badge.svg)](https://github.com/opendefender/Risk/actions/workflows/ci.yml)
  [![Étoiles GitHub](https://img.shields.io/github/stars/opendefender/Risk?style=flat)](https://github.com/opendefender/Risk/stargazers)

  [English](README.md) · **Français**
</div>

---

## Pourquoi OpenDefender Risk

La plupart des outils de gestion des risques vous donnent un nombre et vous demandent de lui faire confiance. OpenDefender Risk vous donne le calcul.

- **Un score vérifiable.** `0.85 × 9.5 × 3.0 = 24.2 → Critical` : probabilité × impact × criticité de l'actif, la même formule pour chaque risque.
- **Le risque en argent.** Une perte annuelle attendue par risque, de type FAIR, calculée en XAF et affichée en huit devises (Beta).
- **Les référentiels régionaux à côté des référentiels mondiaux.** COBAC, BCEAO et ANTIC Cameroun sont livrés avec ISO 27001, NIST CSF, SOC 2, DORA et NIS2, reformulés et en attente de revue professionnelle.
- **À vous de le faire tourner.** Cœur sous AGPL-3.0, un script d'installation, aucune limite d'utilisateurs, de risques ou d'actifs en auto-hébergement (Beta).
- **Des affirmations prouvées.** Chaque fonction de cette page porte un niveau de maturité et le test ou la ligne de la claim matrix qui la fonde. Les manques connus sont listés aussi.

> Si OpenDefender Risk vous est utile, une étoile aide d'autres équipes risques à le trouver.

---

## À quoi sert cette page

Ce README s'adresse à qui doit décider si OpenDefender Risk répond à son besoin : une équipe
risques, un RSSI, un consultant qui présélectionne des outils GRC, ou un auditeur qui
vérifie que les affirmations publiques ont une preuve. Chaque fonction ci-dessous porte
un niveau de maturité et la preuve qui le fonde : une ligne de la
[Marketing Claim Matrix](docs/MARKETING_CLAIM_MATRIX.md), ou un chemin de fichier et un
test présents sur `develop`. Une fonction qui n'a ni l'un ni l'autre ne figure pas ici.

OpenDefender Risk tient un registre des risques noté par une formule fixe, relie les risques aux
actifs, fournisseurs, contrôles et preuves, importe des référentiels réglementaires, et
fonctionne comme une application web multi-tenant (API Go, frontend React, PostgreSQL,
Redis).

La version anglaise, [README.md](README.md), porte les mêmes niveaux et les mêmes lignes.

---

## Niveaux de maturité

| Niveau | Ce qu'il signifie | Règle de preuve |
|---|---|---|
| **GA** | Disponible en général. Un utilisateur peut s'y fier tel que décrit. | Une ligne `VERIFIED` dans la claim matrix, posée par `product-verifier`. |
| **Beta** | Disponible, avec une limite nommée. | Une ligne `PARTIAL` dans la claim matrix ; la limite est écrite à côté ci-dessous. |
| **Preview** | Code accessible à un utilisateur dans le produit, pas encore vérifié de bout en bout. | Un chemin de fichier et un test sur `develop` ; aucune ligne `VERIFIED` et aucune affirmation `PARTIAL`. |
| **In Development** | Pas encore accessible à un utilisateur ; le travail est ouvert. | Une issue GitHub ouverte, aucune surface accessible. |
| **Planned** | Prévu, non disponible. Écrit au futur. | Une issue GitHub ouverte ou une entrée de `ROADMAP.md`. |

Une affirmation dont le statut dans la matrice est `MOCKED` ou `ABSENT` n'apparaît jamais
ici comme existante (règle bloquante de la matrice). Les niveaux sont revérifiés contre
la matrice à chaque version.

---

## Fonctions

Les chemins partent de la racine du dépôt. Un fichier de test cité après › se trouve
dans le dossier nommé juste avant. Une route d'interface est le chemin qui suit l'adresse
de l'application.

### 1. Gestion des risques

| Fonction | Niveau | Preuve | Limite connue |
|---|---|---|---|
| Registre des risques : création, modification, import, cycle de vie, chronologie | Preview | `backend/internal/application/risk/` › `create_risk_test.go`, `import_risks_test.go` · UI `frontend/src/features/risks/` | — |
| Score de risque = Probabilité × Impact × Criticité de l'actif, avec les seuils critique / élevé / moyen / faible | Preview | `backend/pkg/scoring/engine.go` · `backend/pkg/scoring/scorer_test.go` (`TestCalculate_Nominal_Cases`, `TestToCriticality_Thresholds`) · [docs/SCORE_ENGINE_FORMULA.md](docs/SCORE_ENGINE_FORMULA.md) | — |
| SmartScore (0–100, huit facteurs pondérés), affiché à côté du score de risque, sans jamais le remplacer | Preview | `backend/pkg/scoring/smart.go` · `backend/pkg/scoring/smart_test.go` | Soumis au plan sur les offres hébergées (`smart_score`, `backend/pkg/entitlements/entitlements.go`). |
| Plans de traitement avec sous-actions | Preview | `backend/internal/application/mitigation/` › `create_plan_usecase_test.go`, `complete_subaction_usecase_test.go` | — |
| Quantification financière de type FAIR (SLE, ARO, ALE, ALE résiduel, ROSI), calculée en XAF et présentée dans huit devises ; ALE déterministe par risque sur tous les plans hébergés, tableau de bord du portefeuille et Monte-Carlo à partir de Pro | Beta | Claim matrix **C-004** · `backend/pkg/crq/` | Les tests du moteur et du handler passent (2026-12-10), mais aucun passage live sur une pile reproductible n'est consigné ; le graphique de projection tronque les libellés de l'axe Y ([#655](https://github.com/opendefender/OpenRisk/issues/655)). |
| Première valeur : une nouvelle organisation obtient une Révélation de posture calculée à partir de ses propres risques et contrôles en moins de 8 minutes | Beta | Claim matrix **C-002** · `tests/e2e/activation.spec.ts` | Les neuf tests d'activation n'ont pas encore passé en une seule exécution sur un runner CI (limite d'authentification) ; `product-verifier` doit reproduire. |
| Checklist d'onboarding qui reflète le travail fait avant son existence | Beta | Claim matrix **C-003** · `backend/internal/infrastructure/repository/gorm_activation_backfill_test.go` | L'étape `profile` ne peut être déduite d'aucun enregistrement. |

### 2. GRC (gouvernance)

| Fonction | Niveau | Preuve | Limite connue |
|---|---|---|---|
| Circuits d'approbation et délégations | Preview | `backend/internal/application/governance/` › `governance_test.go`, `approval_ownership_test.go` · route UI `governance` | — |
| Organisations, membres, invitations et limites de sièges | Preview | `backend/internal/application/membership/` › `invitations_test.go`, `seat_quota_test.go` | — |
| Contrôle d'accès par rôles et jetons d'accès personnels | Preview | `backend/internal/middleware/pat_roles_test.go` (`TestPATRoles_ScopedAdminTokenFailsRoleGuards`) · routes UI `settings/members`, `settings` (onglet jetons d'API) | — |
| Règles d'automatisation et suivi des SLA | Preview | `backend/internal/application/automation/` › `engine_test.go`, `sla_test.go` | — |
| Installation auto-hébergée sans limite d'utilisateurs, de risques, d'actifs, de référentiels, de règles, de scans ni de circuits d'approbation | Beta | Claim matrix **C-008** · `backend/pkg/entitlements/selfhosted_test.go` | Aucun démarrage réel du compose auto-hébergé n'est consigné pour cette affirmation ; aucun écran ne crée encore de compte SSO ([#1165](https://github.com/opendefender/OpenRisk/issues/1165)). |

### 3. Conformité

| Fonction | Niveau | Preuve | Limite connue |
|---|---|---|---|
| Import d'un référentiel personnalisé en JSON (schema_version 1, 2 Mio et 2000 contrôles maximum, tout ou rien) | **GA** | Claim matrix **C-011** | JSON uniquement : ni CSV, ni OSCAL. Le contenu importé est le texte du tenant, non revu. |
| Export d'un référentiel en JSON depuis sa page | **GA** | Claim matrix **C-012** | JSON uniquement. |
| Référentiels réglementaires africains : COBAC R-2016/04, BCEAO 15/2002/CM/UEMOA, ANTIC Cameroun Loi 2010/012 | Beta | Claim matrix **C-005** | Reformulés, en attente de validation professionnelle ; statut de revue `unreviewed` ([#1469](https://github.com/opendefender/OpenRisk/issues/1469)). |
| Quatorze autres référentiels importables (voir [Contenu de conformité](#contenu-de-conformité)) | Preview | `backend/pkg/compliance/catalog_*.go` · `backend/pkg/compliance/catalog_test.go` (`TestExpectedControlCounts`) | Même réserve : reformulés, en attente de validation professionnelle, tous `unreviewed`. |
| Analyse d'écarts et rapport de conformité | Preview | `backend/internal/application/compliance/` › `gap_analysis_test.go`, `generate_compliance_report_test.go` | — |
| Statut des contrôles calculé à partir des preuves et des tests | Preview | `backend/internal/application/controlstatus/` › `compute_test.go` · [docs/adr/0012-control-status-engine.md](docs/adr/0012-control-status-engine.md) | — |
| Exceptions de contrôle | Preview | `backend/internal/application/controlexception/control_exception_test.go` | — |

### 4. Cyber-risque

| Fonction | Niveau | Preuve | Limite connue |
|---|---|---|---|
| Inventaire des actifs, dépendances et topologie | Preview | `backend/internal/application/asset/` › `create_asset_test.go`, `topology_test.go` · UI `frontend/src/features/assets/` | — |
| Découverte d'actifs : 10 collecteurs (AWS, Azure, Google Cloud, Kubernetes, Docker, VMware vCenter, Active Directory, Microsoft 365, GitHub, GitLab) et un agent sur site (nmap) | Beta | Claim matrix **C-006** · `backend/internal/scanner/collectors/` | Les collecteurs AWS, Azure et Google Cloud n'ont aucun test ; aucun scan contre un compte réel n'est consigné. |
| Registre des vulnérabilités et priorisation | Preview | `backend/internal/application/vulnerability/vulnerability_test.go` · `backend/pkg/vulnprio/vulnprio_test.go` | — |
| Registre des incidents, chronologie et post-mortem | Preview | `backend/internal/handler/incident_handler_test.go` (`TestIncidentE2EFlow`, `TestIncident_CrossTenant`) · `backend/internal/application/incident/postmortem_test.go` | L'écran War Room affiche la chronologie d'un incident réel ; l'équipe, les tâches et le chat ne reposent sur aucun service ([#207](https://github.com/opendefender/OpenRisk/issues/207)). |

### 5. Risque tiers

| Fonction | Niveau | Preuve | Limite connue |
|---|---|---|---|
| Registre des fournisseurs, questionnaires envoyés par lien public (sans compte fournisseur), score fournisseur 0–100 qui ne modifie jamais le score d'un risque, relances J-7/J-3/J-1, chaîne fournisseur → actif → risque | Beta | Claim matrix **C-009** · `backend/internal/application/tprm/` | Plans hébergés Business et Enterprise, et toute installation auto-hébergée. Relances non rejouées en conditions réelles ; accès auto-hébergé prouvé par des tests, pas par un démarrage réel. |

### 6. Audit

| Fonction | Niveau | Preuve | Limite connue |
|---|---|---|---|
| Piste d'audit des créations, modifications et suppressions sur les enregistrements auditables, chaînée par hachage, altération détectée | Preview | `backend/internal/infrastructure/audittrail/plugin_test.go` · `backend/internal/handler/audit_trail_e2e_test.go` (`TestAuditTrail_TamperingIsDetectedThroughTheRepository`) · route UI `governance/audit-trail` | — |
| Audits de conformité avec plans de remédiation générés | Preview | `backend/internal/application/complianceaudit/` › `create_audit_test.go`, `generate_remediations_test.go` · route UI `compliance/audits` | — |

### 7. Preuves

| Fonction | Niveau | Preuve | Limite connue |
|---|---|---|---|
| Preuve hachée (SHA-256) au dépôt et revérifiée à chaque téléchargement ; un fichier altéré n'est jamais servi | Beta | Claim matrix **C-010** | Bibliothèque : badge d'assurance par ligne, et notification quand un téléchargement est refusé pour intégrité. Tiroir de preuve : section de provenance avec empreinte et état de signature, et alerte d'intégrité quand un téléchargement est refusé. Le résultat d'intégrité d'un téléchargement servi n'apparaît que là où l'en-tête de réponse parvient au navigateur ([#1451](https://github.com/opendefender/OpenRisk/issues/1451)) ; une modification coordonnée du fichier et de son empreinte enregistrée n'est pas détectée. |
| Bibliothèque de preuves, vue des preuves manquantes, suivi des expirations | Preview | `backend/internal/application/evidence/` › `usecases_test.go`, `missing_test.go` · `backend/internal/infrastructure/workers/evidence_expiry_worker_test.go` · route UI `compliance/evidence` | — |
| Chaîne de garde des preuves en ajout seul, chaînée dans la piste d'audit | In Development | [#1450](https://github.com/opendefender/OpenRisk/issues/1450) | — |
| Coffre de preuves inviolable | Planned | [#380](https://github.com/opendefender/OpenRisk/issues/380) : stockera les preuves de sorte que toute modification ultérieure soit détectable | — |

### 8. Renseignement sur les menaces

| Fonction | Niveau | Preuve | Limite connue |
|---|---|---|---|
| Liste des menaces par tenant, avec écartement | Preview | `backend/internal/application/threatintel/threatintel_test.go` · route UI `threat-intel` | Soumis au plan sur les offres hébergées (`cti`). |
| Correspondance des CVE avec les actifs (NVD CPE) et enrichissement des vulnérabilités | Preview | `backend/pkg/cti/nvd_cpe_test.go` · `backend/internal/application/vulnerability/cti_enrich_test.go` | — |

### 9. IA

| Fonction | Niveau | Preuve | Limite connue |
|---|---|---|---|
| Assistant IA : suggestions de plans de traitement, détection de risques émergents, synthèse d'audit, analyse de preuves | Preview | `backend/internal/application/ai/ai_test.go` · route UI `ai/emerging-risks` | Code Enterprise Edition (`LicenseRef-OpenRisk-Commercial`) ; soumis au plan sur les offres hébergées (`ai_advisor`). |
| Sans clé d'API, un assistant déterministe à base de modèles de texte répond à la place d'un modèle | Preview | `backend/pkg/ai/factory.go` · `backend/pkg/ai/template_advisor_test.go` (`TestNewAdvisor_FallsBackToTemplateWithoutKey`) | Testé unitairement seulement. La preuve de bout en bout, et la liste publiée de ce qui change sans clé, sont ouvertes dans [#559](https://github.com/opendefender/OpenRisk/issues/559). |

---

## Architecture

Chaque composant est décrit à partir du code existant ; le dossier indiqué permet de le vérifier.

| Composant | Ce qui existe | Où |
|---|---|---|
| Frontend | React 19, TypeScript, Zustand, Tailwind, React Router ; un dossier par fonction | `frontend/src/features/`, `frontend/src/App.tsx` (routes) |
| API | API REST Go et Fiber v2 sous `/api/v1` ; handlers et middlewares (authentification, RBAC, portes de plan, limites de débit, en-têtes de sécurité) | `backend/internal/handler/`, `backend/internal/middleware/`, `backend/cmd/server/main.go` (racine de composition) |
| Domaine et cas d'usage | Entités sans import de framework ; un cas d'usage par fichier | `backend/internal/domain/`, `backend/internal/application/` |
| Moteurs partagés | Score de risque, SmartScore, quantification FAIR, référentiels de conformité, score fournisseur, droits par plan | `backend/pkg/scoring/`, `backend/pkg/crq/`, `backend/pkg/compliance/`, `backend/pkg/vendorscore/`, `backend/pkg/entitlements/` |
| PostgreSQL 16 | Une base, via des dépôts GORM ; migrations SQL versionnées. Les requêtes propres à un tenant filtrent sur `tenant_id` ; un registre des routes et une suite de sondes inter-tenants le vérifient | `migrations/`, `backend/internal/infrastructure/repository/`, `backend/internal/security/isolation/coverage_test.go`, `backend/internal/security/crosstenant/suite_test.go` |
| Redis | Cache, compteurs de limites de débit, canaux pub/sub | `backend/internal/infrastructure/redis/`, `backend/internal/middleware/ratelimit.go`, `backend/pkg/events/events.go` (noms des canaux) |
| Événements | Pub/sub Redis entre l'API et les workers ; une outbox transactionnelle dans PostgreSQL relayée aux navigateurs par Server-Sent Events. Aucun broker de messages externe | `backend/pkg/events/`, `backend/internal/application/realtime/outbox_relay_test.go`, [docs/adr/0010-realtime-transactional-outbox.md](docs/adr/0010-realtime-transactional-outbox.md) |
| Workers | Tâches de fond lancées dans le processus du serveur : recalcul des scores, scans, relances, expirations, rapports, relais de l'outbox, rétention | `backend/internal/infrastructure/workers/` |
| Intégrations | Collecteurs d'actifs, ticketing, recherches OSV et NVD, e-mail ; les requêtes sortantes passent par une garde SSRF | `backend/internal/scanner/collectors/`, `backend/pkg/ticketing/`, `backend/internal/infrastructure/osv/`, `backend/pkg/netguard/` |
| IA | Une interface `Advisor` : un assistant adossé à Anthropic quand `ANTHROPIC_API_KEY` est défini, un assistant déterministe sinon | `backend/pkg/ai/`, `backend/internal/application/ai/` |

La sécurité au niveau des lignes de PostgreSQL est proposée, pas implémentée
([docs/adr/0011-postgres-row-level-security.md](docs/adr/0011-postgres-row-level-security.md)).
Décisions d'architecture : [docs/adr/](docs/adr/).

---

## Performance

**Aucune publiée.** Du code de benchmark existe (`tests/performance_benchmark_test.go`,
[docs/LOAD_TESTING_PROCEDURE.md](docs/LOAD_TESTING_PROCEDURE.md)), mais aucun résultat
n'a été publié avec sa commande, son matériel et sa date. Tant qu'il n'y en a pas, ce
README n'avance aucun chiffre de latence, de débit ni de volumétrie.

Le seul chiffre d'activation publié par OpenDefender Risk est le délai de 8 minutes jusqu'à la
première valeur (claim matrix C-002, Beta).

---

## Sécurité

Chaque contrôle listé a son code et un test.

| Contrôle | Code | Test |
|---|---|---|
| Mots de passe hachés en Argon2id, sel aléatoire par empreinte | `backend/internal/auth/password_hasher.go` | `backend/internal/auth/password_hasher_test.go` (`TestArgon2id_HashAndVerifyRoundTrip`, `TestArgon2id_SaltIsRandomPerHash`) |
| Politique de mot de passe : longueur, classes de caractères, mots de passe faibles refusés | `backend/pkg/pwpolicy/` | `backend/pkg/pwpolicy/pwpolicy_test.go` |
| Jetons d'accès signés avec expiration ; les autres types de jeton refusés là où un jeton d'accès est attendu | `backend/pkg/auth/` | `backend/pkg/auth/jwt_test.go` (`TestValidateAccessToken_Expired`, `TestValidateAccessToken_RejectsTypedTokens`) |
| Authentification multifacteur (TOTP, codes de secours) | `backend/pkg/otp/`, `backend/internal/handler/auth/` | `backend/internal/handler/auth/mfa_challenge_e2e_test.go`, `backend/internal/handler/auth/mfa_regenerate_backup_codes_e2e_test.go` |
| Limites de débit, plus strictes sur les points d'authentification | `backend/internal/middleware/ratelimit.go`, `backend/internal/middleware/auth_limits.go` | `backend/internal/middleware/ratelimit_test.go`, `backend/internal/middleware/auth_limits_test.go` |
| En-têtes de sécurité (CSP ; HSTS sous TLS) | `backend/internal/middleware/` | `backend/internal/middleware/securityheaders_test.go` (`TestSecurityHeaders_EmitsCSP`, `TestSecurityHeaders_EmitsHSTSOverTLS`) |
| Isolation des tenants : chaque route paramétrée porte une décision d'isolation consignée ; sondes inter-tenants | `backend/internal/security/isolation/registry.go` | `backend/internal/security/isolation/coverage_test.go` (`TestEveryParameterisedRouteHasAnIsolationDecision`), `backend/internal/security/crosstenant/suite_test.go` |
| Requêtes sortantes vers des adresses privées et internes bloquées (garde SSRF) | `backend/pkg/netguard/` | `backend/pkg/netguard/netguard_test.go` |
| Piste d'audit chaînée par hachage, altération détectée | `backend/internal/infrastructure/audittrail/` | `backend/internal/handler/audit_trail_e2e_test.go` |
| La production refuse de démarrer sans ses secrets | `backend/cmd/server/` | `backend/cmd/server/production_secrets_test.go` |

**Écarts connus**

- Les artefacts de version et les images conteneur ne sont pas signés ([#795](https://github.com/opendefender/OpenRisk/issues/795)).
- Aucune version n'a encore livré de SBOM. Le pipeline existe ; l'affirmation reste hors
  de cette page tant qu'une vraie version n'en porte pas (claim matrix C-007).
- SAML2 est désactivé tant que les assertions signées ne sont pas vérifiées ; ses points
  d'entrée renvoient vers l'écran de connexion ([#1045](https://github.com/opendefender/OpenRisk/issues/1045)).
  Les fournisseurs OAuth2 se configurent, mais aucun écran ne crée encore de compte SSO
  ([#1165](https://github.com/opendefender/OpenRisk/issues/1165)).
- Les preuves ne sont pas stockées dans un coffre inviolable ([#380](https://github.com/opendefender/OpenRisk/issues/380)).
- La sécurité au niveau des lignes de PostgreSQL n'est pas en place ; l'isolation est
  assurée par l'application (ADR 0011, proposée).

OpenDefender Risk n'est livré avec aucun mot de passe par défaut. Pour signaler une vulnérabilité,
voir [SECURITY.md](SECURITY.md).

---

## Contenu de conformité

Référentiels livrés avec le produit et importables par un tenant. Les nombres de
contrôles sont ceux que renvoie `Get(key)` dans `backend/pkg/compliance/`, verrouillés
par `TestExpectedControlCounts` dans `backend/pkg/compliance/catalog_test.go`.

> **Reformulés, en attente de validation professionnelle.** Les descriptions des
> contrôles sont des reformulations synthétiques, pas le texte réglementaire. Chaque
> référentiel ci-dessous a le statut de revue `unreviewed` (`Catalog.Review` dans
> `backend/pkg/compliance/catalog.go`, servi par `GET /api/v1/compliance/catalogs`).
> Faites-les relire par un professionnel qualifié avant de vous en servir dans un audit
> réel. L'enregistrement de la revue est suivi dans
> [#1469](https://github.com/opendefender/OpenRisk/issues/1469).

| Référentiel | Édition | Contrôles | Portée | Clé |
|---|---|---|---|---|
| COBAC (CEMAC) — contrôle interne | R-2016/04 | 45 | Obligations de contrôle interne | `cobac` |
| BCEAO / UEMOA — systèmes de paiement | Règlement 15/2002/CM/UEMOA | 35 | Le règlement et ses instructions | `bceao` |
| ANTIC (Cameroun) — cybersécurité | Loi 2010/012 | 25 | Obligations des opérateurs et des autorités de certification | `antic-cm` |
| ISO/IEC 27001 | 2022 | 93 | Contrôles de l'annexe A | `iso27001-2022` |
| ISO/IEC 27005 | 2022 | 19 | Activités du processus, clauses 5 à 10 | `iso27005-2022` |
| ISO 22301 | 2019 | 32 | Clauses 4 à 10, avec les sous-clauses de 8.2 et 8.4 | `iso22301-2019` |
| ISO 31000 | 2018 | 22 | Principes, composantes du cadre, activités du processus | `iso31000-2018` |
| NIST Cybersecurity Framework | 2.0 | 22 | Catégories (6 fonctions) | `nist-csf-2.0` |
| NIST SP 800-53 | Rev. 5 | 287 | Référentiel de base MODERATE de SP 800-53B seulement (contrôles et améliorations), pas le catalogue complet | `nist-800-53-r5` |
| CIS Critical Security Controls | 8 | 18 | Niveau famille : les 18 contrôles, pas les mesures détaillées | `cis-v8` |
| SOC 2 (Trust Services Criteria) | 2017 (rév. 2022) | 51 | Common Criteria et les critères A, C, PI, P | `soc2-tsc` |
| PCI DSS | 4.0 | 12 | Niveau famille : les 12 exigences principales, pas les sous-exigences | `pci-dss-4.0` |
| HIPAA Security Rule | 45 CFR Part 164 Subpart C | 22 | Normes administratives, physiques, techniques, organisationnelles et documentaires | `hipaa-security` |
| RGPD (UE 2016/679) | 2016 | 22 | Articles opérationnels clés seulement | `gdpr-2016-679` |
| NIS2 (UE 2022/2555) | 2022 | 77 | Art. 20, 21, 23 et l'annexe du règlement d'exécution (UE) 2024/2690 | `nis2-2022-2555` |
| DORA (UE 2022/2554) | 2022 | 105 | Paragraphes visant les entités, art. 5 à 30, et art. 45 | `dora-2022-2554` |
| SOX (Sarbanes-Oxley) | 2002 | 10 | Six sections de la loi et quatre domaines ITGC | `sox-2002` |

Livrer un référentiel n'est pas une certification, et OpenDefender Risk n'en détient aucune.

---

## Démarrage rapide (auto-hébergement)

Prérequis : Docker avec Docker Compose, et Git. Le dimensionnement est décrit dans
[docs/SELF_HOSTING.md](docs/SELF_HOSTING.md).

```bash
git clone https://github.com/opendefender/Risk.git
cd Risk
./install.sh
```

L'installeur génère la paire de clés RS256 et chaque secret, démarre PostgreSQL, Redis,
l'API et le frontend, attend qu'ils soient opérationnels, et affiche les identifiants de
l'administrateur qu'il a créé. Aucun fichier n'est modifié à la main, et le relancer
conserve votre configuration, vos clés et ce compte. Le workflow
[`selfhost-install.yml`](.github/workflows/selfhost-install.yml) l'exécute sur un runner
Ubuntu 24.04 neuf, se connecte avec les identifiants affichés, relance l'installeur et
vérifie une sauvegarde et sa restauration.

Une installation auto-hébergée rattache chaque organisation au plan auto-hébergé
(`OPENRISK_DEPLOYMENT=self_hosted`) : aucune limite, quantification FAIR et risque
fournisseurs compris (claim matrix C-008, C-009). Mises à jour, sauvegardes et droits :
[docs/SELF_HOSTING.md](docs/SELF_HOSTING.md). Kubernetes :
[docs/KUBERNETES_DEPLOYMENT.md](docs/KUBERNETES_DEPLOYMENT.md) et le chart dans
`helm/openrisk/`. Pour développer OpenDefender Risk :
[docs/LOCAL_DEVELOPMENT.md](docs/LOCAL_DEVELOPMENT.md).

---

## Limites connues

- Aucune fonction n'est GA en dehors de l'import et de l'export de référentiels (C-011,
  C-012). Tout le reste reste Beta ou Preview jusqu'à vérification par `product-verifier`.
- Aucun référentiel de conformité n'a été relu par un professionnel qualifié ([#1469](https://github.com/opendefender/OpenRisk/issues/1469)).
- Aucun benchmark de performance n'est publié.
- Les artefacts de version ne sont pas signés et aucune version n'a livré de SBOM ([#795](https://github.com/opendefender/OpenRisk/issues/795), C-007).
- SAML2 est désactivé et aucun écran ne crée de compte SSO ([#1045](https://github.com/opendefender/OpenRisk/issues/1045), [#1165](https://github.com/opendefender/OpenRisk/issues/1165)).
- Les signatures de preuve sont stockées mais jamais vérifiées : aucune signature n'est donc affichée comme vérifiée (le tiroir n'en afficherait une que si le serveur la déclarait vérifiée, ce qu'il ne fait jamais aujourd'hui) ; la chaîne de garde est en développement ([#1450](https://github.com/opendefender/OpenRisk/issues/1450)).
- Le repli de l'IA sans clé d'API est testé unitairement, pas prouvé de bout en bout ([#559](https://github.com/opendefender/OpenRisk/issues/559)).

---

## Feuille de route

Rien dans cette section n'est disponible aujourd'hui. Le statut par module est dans
[ROADMAP.md](ROADMAP.md) ; le travail est suivi dans les jalons GitHub :

- [v1.0 — Launch](https://github.com/opendefender/OpenRisk/milestone/21) : apportera la chaîne de garde des preuves ([#1450](https://github.com/opendefender/OpenRisk/issues/1450)) et l'enregistrement de la revue des référentiels ([#1469](https://github.com/opendefender/OpenRisk/issues/1469)).
- [trust-v1](https://github.com/opendefender/OpenRisk/milestone/11) : signera les artefacts de version et les images ([#795](https://github.com/opendefender/OpenRisk/issues/795)).
- [Release 1.4 — Evidence Fabric](https://github.com/opendefender/OpenRisk/milestone/15) : ajoutera le coffre de preuves inviolable ([#380](https://github.com/opendefender/OpenRisk/issues/380)) et l'écran de la chaîne de garde ([#1450](https://github.com/opendefender/OpenRisk/issues/1450)).
- [Release 1.5 — Governed AI](https://github.com/opendefender/OpenRisk/milestone/16)
- [Release 1.6 — IT-native & Ecosystem](https://github.com/opendefender/OpenRisk/milestone/17)

Une comparaison avec d'autres éditeurs GRC sera publiée avec
[#406](https://github.com/opendefender/OpenRisk/issues/406) ; ce README n'en contient aucune.

---

## Documentation

| Document | Objet |
|---|---|
| [docs/SELF_HOSTING.md](docs/SELF_HOSTING.md) | Installer, mettre à jour et sauvegarder une instance auto-hébergée |
| [docs/LOCAL_DEVELOPMENT.md](docs/LOCAL_DEVELOPMENT.md) | Environnement de développement |
| [docs/KUBERNETES_DEPLOYMENT.md](docs/KUBERNETES_DEPLOYMENT.md) | Déploiement Kubernetes |
| [docs/API_REFERENCE.md](docs/API_REFERENCE.md) | Référence de l'API |
| [docs/PRICING.md](docs/PRICING.md) | Plans hébergés et droits d'une installation auto-hébergée |
| [docs/MARKETING_CLAIM_MATRIX.md](docs/MARKETING_CLAIM_MATRIX.md) | Chaque affirmation publique avec sa preuve |
| [docs/adr/](docs/adr/) | Décisions d'architecture |

Ces documents sont rédigés en anglais.

---

## Licence

OpenDefender Risk est **open-core** :

- **Community Edition** (la plateforme GRC de base) — **GNU AGPL v3.0** ([`LICENSE`](LICENSE)).
  Libre d'auto-héberger, d'étudier, de modifier et de redistribuer. La clause réseau de
  l'AGPL impose à quiconque exploite un cœur **modifié** comme service hébergé de
  publier ses modifications sous AGPL.
- **Enterprise Edition** (SSO avancé, copilote IA, connecteurs premium et SOAR,
  gestion multi-organisation) — **OpenRisk Commercial License**
  ([`LICENSE.commercial`](LICENSE.commercial)), utilisée dans le cadre d'un abonnement payant.
- **Le design system** (`frontend/design-system/` et `frontend/src/shared/ds/`)
  — **Apache License 2.0** ([`frontend/design-system/LICENSE`](frontend/design-system/LICENSE)).
  Volontairement permissive : les tokens et primitives sont faits pour être copiés et
  étendus, y compris par du code commercial. L'attribution figure dans
  [`NOTICE`](frontend/design-system/NOTICE). Apache-2.0 n'accorde aucun droit de
  marque : les noms et logos OpenRisk et OpenDefender ne sont pas couverts.

Chaque fichier source déclare son édition par son en-tête `SPDX-License-Identifier`
(`AGPL-3.0-only`, `LicenseRef-OpenRisk-Commercial` ou `Apache-2.0`). La frontière qui
fait foi entre les trois est [`LICENSING.md`](LICENSING.md).

Licences commerciales : **licensing@opendefender.io**

---

## Contribuer et obtenir de l'aide

- Contribuer : [CONTRIBUTING.md](CONTRIBUTING.md)
- Bogues et demandes : [issues GitHub](https://github.com/opendefender/OpenRisk/issues)
- Discussions : [discussions GitHub](https://github.com/opendefender/OpenRisk/discussions)
- Signalement de sécurité : [SECURITY.md](SECURITY.md)

Vérifier cette page : `node scripts/ci/check-readme-paths.mjs` échoue sur tout chemin ou
nom de test cité ici qui n'existe pas.
