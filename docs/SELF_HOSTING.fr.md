# Auto-héberger OpenRisk — mise à jour, sauvegarde et restauration

Ce document ne reprend que deux sections de [SELF_HOSTING.md](SELF_HOSTING.md),
en français : « Mise à jour » et « Sauvegarde et restauration ». Le reste du
guide (installation, configuration, Helm, dépannage) n'existe qu'en anglais.

## Mise à jour

```bash
cd Risk                             # votre clone ; ~/openrisk si installé via curl, OpenRisk pour un ancien clone
git pull
./scripts/backup.sh                 # 1. toujours sauvegarder d'abord
./scripts/migrate-uploads.sh        # 2. AVANT que le conteneur backend soit recréé
cd deploy/selfhost
docker compose pull || true         # si vous utilisez des images préconstruites
docker compose up -d --build        # 3. reconstruit et redémarre ; les migrations s'appliquent au démarrage
```

Relancer `./scripts/install.sh` fait la même chose : il exécute lui-même
`scripts/migrate-uploads.sh` et s'arrête si celui-ci échoue, avant de recréer
quoi que ce soit.

### Fichiers déposés (preuves et exports) — #1502

Avant #1502, le fichier compose ne gardait sur un volume que
`/app/uploads/exports`. Chaque fichier de preuve vivait dans le conteneur
backend lui-même et disparaissait à chaque recréation de ce conteneur, ce que
`docker compose up -d --build` fait à chaque mise à jour. Le fichier compose
monte désormais un seul volume, `openrisk_uploads`, sur tout `/app/uploads`.

`scripts/migrate-uploads.sh` déplace une seule fois les fichiers d'une
installation antérieure dans ce volume : ceux encore présents dans le conteneur
backend (démarré ou arrêté), et les exports de l'ancien volume
`openrisk_exports`, placés sous `exports/`. Il n'écrase jamais un fichier déjà
présent dans le volume et ne supprime rien ; il écrit le marqueur
`.migrated-uploads-v1` en dernier, si bien qu'une exécution interrompue se
relance simplement. Une fois le marqueur posé, il ne fait plus rien.

**L'ordre compte.** La migration lit les fichiers dans l'ancien conteneur
backend. Si ce conteneur a déjà été recréé avec le nouveau fichier compose, les
fichiers qu'il contenait sont perdus et aucun script ne peut les récupérer :
restaurez la sauvegarde faite à l'étape 1. Une sauvegarde faite par
`scripts/backup.sh` à partir de cette version les contient, même prise avant la
migration. Une sauvegarde faite par une version antérieure ne contient que les
exports : une preuve déposée avant ce correctif et non migrée ne peut pas en
être récupérée.

Le volume `openrisk_exports` n'est plus monté mais il est conservé pour cette
version (la migration le lit) ; une version ultérieure le supprimera.

## Sauvegarde et restauration

```bash
./scripts/backup.sh                 # → backups/openrisk-backup-<horodatage>.tar.gz
./scripts/restore.sh backups/openrisk-backup-<horodatage>.tar.gz
```

L'archive contient le dump Postgres, le dossier `secrets/` (clés de
chiffrement), le `.env`, `uploads.tgz` (tous les fichiers déposés : preuves et
exports générés) et `uploads.sha256` (l'empreinte SHA-256 de chacun de ces
fichiers). `backup.sh` vérifie l'archive contre ces empreintes avant d'annoncer
un succès. **Stockez-la hors de la machine** : elle contient vos clés.

La restauration écrase la base de données, les secrets et le `.env` actuels, et
remplace les fichiers déposés de même nom (les fichiers absents de la sauvegarde
sont laissés en place). Elle vérifie chaque fichier restauré contre
`uploads.sha256` et affiche combien elle en a vérifié. Une sauvegarde faite
avant #1502 contient un `exports.tgz` et pas de `uploads.tgz` : ses exports sont
restaurés sous `/app/uploads/exports`, et elle ne contient aucun fichier de
preuve.

Les deux scripts s'arrêtent avec un code de sortie non nul, en nommant l'étape,
à la moindre erreur : une copie qui échoue, une archive qui échoue ou une
empreinte qui ne correspond pas. Avant #1502, ils ignoraient l'échec de la copie
des fichiers et annonçaient quand même un succès.
