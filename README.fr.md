# giga-simple-habit-tracker

Un journal auto-hébergé de ce que tu fais vraiment : repas, sommeil, sport, musique, livres, films,
jeux vidéo, sorties. Tu le racontes à ton agent IA, il le note par [MCP](https://modelcontextprotocol.io) ; l'appli affiche
les statistiques. Un binaire Go, un fichier SQLite, quelques Mo de RAM.

[English version](README.md)

> « Hier soir j'ai mangé une raclette avec 4 patates, et après j'ai couru une demi-heure. »

L'agent calcule les calories, devine les tags (végétarien, resto…), range la course sous ton sujet
« Course » existant, et te prévient si ce dîner était déjà noté.

![L'année : jours pour chaque tag de repas, sommeil, livres, films et jeux avec le temps passé sur chacun, puis les autres activités mois par mois](docs/screenshots/review.fr.png)

<p align="center">
  <img src="docs/screenshots/activity.fr.png" width="62%" alt="Jeux vidéo : temps par mois, et heures passées sur chaque titre depuis le début">
  <img src="docs/screenshots/phone.fr.png" width="30%" alt="Calendrier du mois sur téléphone : une barre par activité et les calories de chaque jour">
</p>

- **Statistiques** par semaine, mois et année, comparées à ton propre rythme.
- **Temps par titre** : 18 h sur *Age of Empires II*, avec une recherche pour ne rien saisir en double.
- **Sommeil et jours de maladie, comme tu les racontes** : coucher, réveil, bonne ou mauvaise nuit. Sans
  capteur.
- **Tes activités et tes tags**, et tout se corrige à la main.
- **Privé** : aucune connexion sortante, export JSON. En français ou en anglais, clair et sombre, sur
  téléphone aussi.

Pas d'objectifs, de séries, de rappels ni de comptes : une personne par instance
([périmètre](docs/scope.md), en anglais).

## Installer

```yaml
# compose.yaml
services:
  habits:
    image: ghcr.io/fileboss/giga-simple-habit-tracker:1
    restart: unless-stopped
    ports: ["127.0.0.1:5260:5260"]
    volumes: ["./data:/data"]
    environment:
      HABITS_ORIGIN: https://journal.example.com   # adresse exacte ouverte dans le navigateur
      HABITS_LANG: fr
      TZ: Europe/Paris
```

```sh
mkdir -p data && sudo chown 1000:1000 data
docker compose up -d
docker compose logs habits | grep setup   # lien pour choisir le mot de passe
```

Crée ensuite un jeton dans les réglages : l'appli donne la commande qui connecte Claude Code. Tout
client MCP qui accepte Streamable HTTP et un en-tête personnalisé convient.

Le [guide](docs/GUIDE.md) (en anglais) couvre le reste : durcissement, usage sans HTTPS, configuration,
outils MCP, sauvegarde.

## Modèle de données

![Tables activities, subjects, entries et tags, et leurs liens](docs/diagrams/data-model.svg)

Une entrée est une séance (activité, sujet, minutes), un repas (moment, menu, calories, tags) ou une
nuit (coucher, réveil, qualité) ; [pourquoi](docs/adr). Trois autres tables gardent les
réglages, les sessions du navigateur et les connexions ratées. Dessiné avec
[simple-modelisation](https://github.com/Fileboss/simple-modelisation).

## Licence

MIT
