#!/usr/bin/env bash
set -euo pipefail

base_url="${BASE_URL:-http://localhost:8083}"

while IFS= read -r payload; do
  curl -fsS -X POST -H "Content-Type: application/json" -d "$payload" "$base_url/api/v1/restaurant/create"
  echo
done <<'PAYLOADS'
{"name":"Eleven Madison Park","stars":3,"address":"11 Madison Ave, New York, NY 10010","chef":"Daniel Humm","state":"NY"}
{"name":"Alinea","stars":3,"address":"1723 N Halsted St, Chicago, IL 60614","chef":"Grant Achatz","state":"IL"}
{"name":"Atelier Crenn","stars":3,"address":"3127 Fillmore St, San Francisco, CA 94123","chef":"Dominique Crenn","state":"CA"}
{"name":"The Inn at Little Washington","stars":3,"address":"309 Middle St, Washington, VA 22747","chef":"Patrick O'Connell","state":"VA"}
{"name":"Le Bernardin","stars":3,"address":"155 W 51st St, New York, NY 10019","chef":"Eric Ripert","state":"NY"}
{"name":"The French Laundry","stars":3,"address":"6640 Washington St, Yountville, CA 94599","chef":"Thomas Keller","state":"CA"}
{"name":"Per Se","stars":3,"address":"10 Columbus Cir, New York, NY 10019","chef":"Thomas Keller","state":"NY"}
{"name":"SingleThread","stars":3,"address":"131 North St, Healdsburg, CA 95448","chef":"Kyle Connaughton","state":"CA"}
{"name":"Masa","stars":3,"address":"10 Columbus Cir, New York, NY 10019","chef":"Masayoshi Takayama","state":"NY"}
{"name":"Saison","stars":3,"address":"178 Townsend St, San Francisco, CA 94107","chef":"Richard Lee","state":"CA"}
PAYLOADS
