FROM golang:1.26.11-alpine3.24 AS source
WORKDIR /src
ENV CGO_ENABLED=0 GOTOOLCHAIN=local
COPY go.mod go.sum ./
RUN go mod download
COPY main.go ./
COPY internal/ ./internal/

FROM source AS tests
COPY tests/ ./tests/
CMD ["go", "test", "-mod=readonly", "-count=1", "./..."]

FROM source AS build
RUN go build -mod=readonly -trimpath -o /lifecycle .

FROM scratch AS app
COPY --from=build /lifecycle /lifecycle
USER 65532:65532
ENTRYPOINT ["/lifecycle"]
