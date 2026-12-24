# The web application. The address of the API behind /api is fixed when the image is
# built, so an image belongs to one environment.
#
#   docker build -f deploy/web.Dockerfile --build-arg API_INTERNAL_URL=http://api:8080 \
#     --build-arg NEXT_PUBLIC_SITE_URL=https://www.example.com -t alder-web .
FROM node:22-bookworm-slim AS build
RUN corepack enable
WORKDIR /src
COPY config ./config
COPY web/package.json web/pnpm-lock.yaml web/pnpm-workspace.yaml ./web/
RUN cd web && pnpm install --frozen-lockfile
COPY web ./web
ARG API_INTERNAL_URL
ARG NEXT_PUBLIC_SITE_URL
ENV API_INTERNAL_URL=${API_INTERNAL_URL} NEXT_PUBLIC_SITE_URL=${NEXT_PUBLIC_SITE_URL} \
    APP_ENV=production NEXT_TELEMETRY_DISABLED=1 BUILD_STANDALONE=true
RUN cd web && pnpm build

FROM gcr.io/distroless/nodejs22-debian12:nonroot
WORKDIR /app
ENV NODE_ENV=production NEXT_TELEMETRY_DISABLED=1 HOSTNAME=0.0.0.0 PORT=3000
COPY --from=build /src/web/.next/standalone ./
COPY --from=build /src/web/.next/static ./web/.next/static
COPY --from=build /src/web/public ./web/public
EXPOSE 3000
CMD ["web/server.js"]
