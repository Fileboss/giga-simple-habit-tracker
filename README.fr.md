# giga-simple-habit-tracker

Un journal auto-hébergé de ce que tu fais vraiment : repas, sport, musique, livres, films, jeux vidéo.
Tu le racontes à ton agent IA, il le note par [MCP](https://modelcontextprotocol.io), et l'appli affiche les
statistiques. Un binaire Go, un fichier SQLite, une image d'environ 19 Mo, quelques Mo de RAM.

[English version](README.md)

![Cette semaine : séances et temps par activité comparés au rythme habituel, calories moyennes, puis le calendrier du mois avec les entrées du jour choisi](docs/screenshots/overview.fr.png)

> « Hier soir j'ai mangé une raclette avec 4 patates, et après j'ai couru une demi-heure. »

L'agent calcule les calories aliment par aliment, range la course sous ton sujet « Course » existant, et
te prévient si ce dîner était déjà noté.

| | |
|---|---|
| ![Jeux vidéo : temps par mois, et heures passées sur chaque titre depuis le début](docs/screenshots/activity.fr.png) | <img src="docs/screenshots/phone.fr.png" width="300" alt="Calendrier du mois sur téléphone : une barre par activité et les calories de chaque jour"> |

![L'année : jours pour chaque tag de repas, puis livres, films et jeux avec le temps passé sur chacun, puis les autres activités mois par mois](docs/screenshots/review.fr.png)

## Fonctions

- **Deux sortes d'entrées** : les séances (activité, sujet, durée) et les repas (menu, calories estimées
  par l'agent, avec son calcul).
- **Des tags sur les repas** : végétarien, végan, healthy, resto, ou les tiens. L'agent les devine
  d'après la définition que tu donnes à chacun.
- **Statistiques par semaine, mois et année** : comparées à ton propre rythme au même stade des périodes
  précédentes, tendance, calendriers de l'année et du mois.
- **Temps par titre** : 6 h 30 sur *Le Seigneur des anneaux*, 18 h sur *Age of Empires II*. Les titres
  existants sont proposés pendant la saisie, et l'agent les cherche, pour ne pas en créer deux fois.
- **Le bilan de l'année** : combien de jours végétariens, combien de livres, films et jeux et pour
  quelle durée, temps consacré à chaque activité, à côté de l'année d'avant.
- **Tes activités** : sport, musique, lecture, films et jeux vidéo au départ ; tu peux en ajouter,
  renommer, archiver, et fusionner des sujets.
- **Tout se corrige à la main**, et une entrée supprimée se rétablit pendant 30 jours.
- **Tes données restent chez toi** : aucune connexion sortante, export JSON.
- S'installe sur le téléphone, mode clair et sombre, français ou anglais, amd64, arm64 et arm/v7.

Pas d'objectifs, de séries, de rappels, de base d'aliments ni de comptes multiples : voir le
[périmètre](docs/scope.md) (en anglais).

## Installer

> Aucune version n'est encore publiée. En attendant, lance l'appli depuis les sources :
> `mkdir -p data && HABITS_LANG=fr docker compose up --build`.

```yaml
# compose.yaml
services:
  habits:
    image: ghcr.io/fileboss/giga-simple-habit-tracker:1
    restart: unless-stopped
    user: "1000:1000"
    read_only: true
    cap_drop: [ALL]
    security_opt: ["no-new-privileges:true"]
    mem_limit: 128m
    ports:
      - "127.0.0.1:5260:5260"
    volumes:
      - ./data:/data
    environment:
      HABITS_ORIGIN: https://journal.example.com   # adresse exacte ouverte dans le navigateur
      HABITS_LANG: fr
      TZ: Europe/Paris                             # une journée finit à 4 h dans ce fuseau
```

```sh
mkdir -p data && sudo chown 1000:1000 data
docker compose up -d
docker compose logs habits | grep setup   # lien pour choisir le mot de passe
```

Place l'appli derrière un reverse proxy en HTTPS. Sur un réseau de confiance sans HTTPS, mets l'adresse
`http://` dans `HABITS_ORIGIN` et `true` dans `HABITS_INSECURE_HTTP`.

## Connecter ton agent

Dans l'appli, ouvre les réglages et crée un jeton. Pour Claude Code, l'appli donne la commande complète :

```sh
claude mcp add --transport http --scope user journal https://journal.example.com/mcp \
  --header "Authorization: Bearer habits_…"
```

Tout client MCP qui accepte Streamable HTTP et un en-tête personnalisé convient. La machine qui lance
l'agent doit pouvoir joindre l'appli ; celle-ci peut rester sur un réseau privé.

La liste des outils, la configuration, les sauvegardes et le développement sont décrits dans le
[README anglais](README.md#connect-your-agent).

## Licence

MIT
