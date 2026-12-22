# The web app: TanStack Start built by Nitro into .output (server + its own traced node_modules),
# plus the set-password CLI bundled into one file. The runtime stage has no npm install at all.
# Secrets come from the droplet's .env at run time (compose env_file), never from build args.

FROM node:24-alpine AS build
WORKDIR /app
COPY package.json package-lock.json ./
RUN npm ci
COPY . .
RUN npm run build

FROM node:24-alpine
# Links the GHCR package to the repo, so the workflow's GITHUB_TOKEN can push to it.
LABEL org.opencontainers.image.source=https://github.com/kjj1998/kinji-v2
WORKDIR /app
ENV NODE_ENV=production \
    PORT=3000 \
    # Stay inside compose's 256m memory limit.
    NODE_OPTIONS=--max-old-space-size=192
COPY --from=build --chown=node:node /app/.output ./.output
USER node
EXPOSE 3000
CMD ["node", ".output/server/index.mjs"]
