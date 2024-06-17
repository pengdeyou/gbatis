#!/bin/bash -e

dialects=("postgres" "postgres_simple" "mysql" "mssql" "sqlite")

for dialect in "${dialects[@]}" ; do
  if [ "$GOBATIS_DIALECT" = "" ] || [ "$GOBATIS_DIALECT" = "${dialect}" ]
  then
    GOBATIS_DIALECT=${dialect} go test  --tags "json1"
  fi
done
