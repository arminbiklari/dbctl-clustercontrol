#!/bin/bash
# Basic API test script - tests all new DBA endpoints

set -e

# Configuration
API_KEY="${API_KEY:-test-key}"
CLUSTER="${CLUSTER:-production}"
NODE="${NODE:-db-primary}"
BASE_URL="${BASE_URL:-http://localhost:8081/api/v1}"

RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
NC='\033[0m' # No Color

echo -e "${YELLOW}=== dbctl DBA Features API Test Suite ===${NC}\n"

test_endpoint() {
    local method=$1
    local endpoint=$2
    local description=$3
    local data=$4

    echo -n "Testing: $description ... "

    if [ "$method" = "GET" ]; then
        response=$(curl -s -w "\n%{http_code}" "$BASE_URL$endpoint" \
            -H "X-API-Key: $API_KEY" 2>/dev/null || echo "000")
    else
        response=$(curl -s -w "\n%{http_code}" -X "$method" "$BASE_URL$endpoint" \
            -H "X-API-Key: $API_KEY" \
            -H "Content-Type: application/json" \
            -d "$data" 2>/dev/null || echo "000")
    fi

    http_code=$(echo "$response" | tail -n1)
    body=$(echo "$response" | head -n-1)

    if [ "$http_code" = "200" ] || [ "$http_code" = "202" ] || [ "$http_code" = "201" ]; then
        echo -e "${GREEN}✓ (HTTP $http_code)${NC}"
        echo "  Response: $(echo "$body" | head -c 80)..."
        return 0
    else
        echo -e "${RED}✗ (HTTP $http_code)${NC}"
        echo "  Response: $body"
        return 1
    fi
}

echo -e "${YELLOW}1. VARIABLES MANAGEMENT${NC}"
test_endpoint "GET" "/clusters/$CLUSTER/nodes/$NODE/variables" "Get variables" "" || true
test_endpoint "GET" "/clusters/$CLUSTER/nodes/$NODE/variables/history" "Get variable history" "" || true

echo -e "\n${YELLOW}2. PROCESS MANAGEMENT${NC}"
test_endpoint "GET" "/clusters/$CLUSTER/nodes/$NODE/processlist" "Get process list" "" || true

echo -e "\n${YELLOW}3. SCHEMA BROWSER${NC}"
test_endpoint "GET" "/clusters/$CLUSTER/nodes/$NODE/schemas" "List schemas" "" || true

echo -e "\n${YELLOW}4. SLOW QUERY ANALYSIS${NC}"
test_endpoint "GET" "/clusters/$CLUSTER/nodes/$NODE/slow-queries" "Get slow queries" "" || true
test_endpoint "POST" "/clusters/$CLUSTER/nodes/$NODE/slow-queries/snapshot" "Take snapshot" "{}" || true
test_endpoint "GET" "/clusters/$CLUSTER/slow-queries/history?hours=24" "Get slow query history" "" || true

echo -e "\n${YELLOW}5. INNODB STATUS${NC}"
test_endpoint "GET" "/clusters/$CLUSTER/nodes/$NODE/innodb-status" "Get InnoDB status" "" || true

echo -e "\n${YELLOW}6. USER MANAGEMENT${NC}"
test_endpoint "GET" "/clusters/$CLUSTER/users" "List users" "" || true

echo -e "\n${YELLOW}7. AUDIT LOG${NC}"
test_endpoint "GET" "/audit/log" "Get audit log" "" || true

echo -e "\n${GREEN}=== Test Suite Complete ===${NC}\n"
