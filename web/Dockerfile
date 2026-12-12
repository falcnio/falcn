# Lochin web — standalone Next.js server (ADR 0041). Not Vercel-dependent.
FROM node:22-alpine AS deps
WORKDIR /app
COPY package.json package-lock.json ./
RUN npm ci

FROM node:22-alpine AS builder
WORKDIR /app
COPY --from=deps /app/node_modules ./node_modules
COPY . .
# LOCHIN_API_URL is needed at build only for the /backend rewrite targets
# baked into routes-manifest; the runtime rewrite reads the same env at
# server start. Server fetches always use runtime env.
ARG LOCHIN_API_URL=http://127.0.0.1:8080
ENV LOCHIN_API_URL=$LOCHIN_API_URL
RUN npm run build

FROM node:22-alpine AS runner
WORKDIR /app
ENV NODE_ENV=production
RUN addgroup -S lochin && adduser -S lochin -G lochin
COPY --from=builder /app/public ./public
COPY --from=builder --chown=lochin:lochin /app/.next/standalone ./
COPY --from=builder --chown=lochin:lochin /app/.next/static ./.next/static
USER lochin
EXPOSE 3000
ENV PORT=3000 HOSTNAME=0.0.0.0
CMD ["node", "server.js"]
