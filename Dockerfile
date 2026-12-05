# eqa: binário estático (~10 MB), sem shell, sem root.
FROM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
ARG VERSAO=dev
RUN mkdir /dados
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.versao=${VERSAO}" -o /eqa ./cmd/eqa

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /eqa /usr/local/bin/eqa
# o volume nomeado herda o dono desta pasta (nonroot = 65532)
COPY --from=build --chown=65532:65532 /dados /dados
USER nonroot:nonroot
ENTRYPOINT ["/usr/local/bin/eqa"]
CMD ["servir", "--endereco", ":8160", "--dados", "/dados"]
