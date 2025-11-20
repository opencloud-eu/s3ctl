FROM golang:1.25-alpine AS build

COPY . /go

RUN apk add bash make git

RUN make build


FROM scratch

COPY --from=build /go/bin/s3ctl /s3ctl

CMD [ "/s3ctl" ]
