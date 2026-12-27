FROM golang:1.26 AS build
WORKDIR /src
COPY . .
RUN CGO_ENABLED=0 go build -o /podset ./podset

FROM gcr.io/distroless/static:nonroot
COPY --from=build /podset /podset
ENTRYPOINT ["/podset"]
