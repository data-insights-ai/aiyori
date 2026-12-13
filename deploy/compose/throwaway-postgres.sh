# SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
# Sourced by restore-test.sh: a PostgreSQL of the stack's own image
# beside the host's stack, without network, data in memory, with the
# logins of init.sql and trust on its own socket and loopback only, as it
# lives only as long as the script that started it.
#
#   throwaway_postgres <container name> <image>

throwaway_postgres() {
	local name=$1 image=$2
	local init
	init=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/postgres/init.sql
	docker run -d --name "$name" --network none --read-only --cap-drop ALL \
		--security-opt no-new-privileges --user 70:70 \
		--tmpfs /var/lib/postgresql:uid=70,gid=70 --tmpfs /var/run/postgresql:uid=70,gid=70 --tmpfs /tmp \
		-e POSTGRES_DB=aiyori -e POSTGRES_HOST_AUTH_METHOD=trust \
		-v "$init:/docker-entrypoint-initdb.d/init.sql:ro" \
		"$image" >/dev/null

	# The entrypoint runs init.sql on a temporary server first; the final
	# one starts after it logs that the init process is complete. grep -c
	# reads to the end: with pipefail, grep -q could stop docker logs with
	# SIGPIPE and fail the pipe although it matched.
	local tries=0
	until docker logs "$name" 2>&1 | grep -c "PostgreSQL init process complete" >/dev/null &&
		docker exec "$name" pg_isready -q -h /var/run/postgresql; do
		tries=$((tries + 1))
		[ "$tries" -lt 120 ] || { echo "PostgreSQL in $name did not start" >&2; docker logs "$name" >&2; return 1; }
		sleep 1
	done
}
