# Development image for the frontend: Vite with hot module replacement. `docker compose
# watch` syncs edits into /app/resources and Vite picks them up at once.
FROM node:22-alpine
WORKDIR /app

COPY package.json package-lock.json ./
RUN npm ci

COPY vite.config.ts tsconfig.json ./
COPY dev/vite.config.ts dev/
COPY resources/ resources/

CMD ["npx", "vp", "dev", "--config", "dev/vite.config.ts"]
