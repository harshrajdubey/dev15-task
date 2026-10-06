FROM node:22-alpine AS build
WORKDIR /app
COPY package.json package-lock.json ./
RUN npm ci
COPY . .
RUN npm run build

FROM node:22-alpine
RUN npm install -g serve@14.2.4
WORKDIR /app
COPY --from=build /app/dist ./dist
ARG FRONTEND_PORT=3000
ENV FRONTEND_PORT=${FRONTEND_PORT}
EXPOSE ${FRONTEND_PORT}
CMD ["sh", "-c", "exec serve -s dist -l tcp://0.0.0.0:${FRONTEND_PORT}"]
