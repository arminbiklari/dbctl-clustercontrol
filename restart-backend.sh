#!/bin/bash
# Backend restart script - compiles and restarts dbctld with all required env vars

set -e

PROJECT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
cd "$PROJECT_DIR"

# Colors for output
RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
BLUE='\033[0;34m'
NC='\033[0m' # No Color

echo -e "${BLUE}═══════════════════════════════════════════════════════════════${NC}"
echo -e "${BLUE}  dbctl Backend Restart Script${NC}"
echo -e "${BLUE}═══════════════════════════════════════════════════════════════${NC}"

# Step 1: Kill existing process
echo -e "${YELLOW}→ Stopping existing dbctld process...${NC}"
if pkill -f "dbctld --config" 2>/dev/null; then
  sleep 1
  echo -e "${GREEN}✓ Process stopped${NC}"
else
  echo -e "${GREEN}✓ No existing process found${NC}"
fi

# Step 2: Build backend
echo -e "${YELLOW}→ Building backend...${NC}"
if go build -o dbctld ./cmd/dbctld/main 2>&1; then
  echo -e "${GREEN}✓ Build successful${NC}"
  ls -lh dbctld | awk '{print "  Binary size: " $5}'
else
  echo -e "${RED}✗ Build failed${NC}"
  exit 1
fi

# Step 3: Start backend with environment variables
echo -e "${YELLOW}→ Starting dbctld on port 8082...${NC}"

export DBCTL_REPLICATION_PASSWORD="${DBCTL_REPLICATION_PASSWORD:-demo_password}"
export DBCTL_MANAGEMENT_PASSWORD="${DBCTL_MANAGEMENT_PASSWORD:-demo_password}"
export HMAC_SECRET="${HMAC_SECRET:-test-secret}"
export DBCTL_ENCRYPTION_KEY="${DBCTL_ENCRYPTION_KEY:-VF8Vy+lM2Z+dfLUDXwkX9jYig/qXYmC0XagCuCT0wtQ=}"
export DBCTL_DB_USER="${DBCTL_DB_USER:-postgres}"
export DBCTL_DB_PASSWORD="${DBCTL_DB_PASSWORD:-oapeu3Kagh5deib}"
export VAULT_TOKEN="${VAULT_TOKEN:-test}"

./dbctld --config config.yaml 2>&1 &
BACKEND_PID=$!

# Step 4: Wait for backend to be ready
echo -e "${YELLOW}→ Waiting for backend to be ready...${NC}"
MAX_ATTEMPTS=30
ATTEMPT=0

while [ $ATTEMPT -lt $MAX_ATTEMPTS ]; do
  if curl -s http://localhost:8082/api/v1/health 2>/dev/null | grep -q "ok"; then
    echo -e "${GREEN}✓ Backend is ready${NC}"
    break
  fi
  ATTEMPT=$((ATTEMPT + 1))
  sleep 1
  echo -n "."
done

if [ $ATTEMPT -eq $MAX_ATTEMPTS ]; then
  echo -e "${RED}✗ Backend failed to start${NC}"
  exit 1
fi

# Step 5: Show status
echo ""
echo -e "${BLUE}═══════════════════════════════════════════════════════════════${NC}"
echo -e "${GREEN}✓ Backend is running${NC}"
echo -e "${BLUE}═══════════════════════════════════════════════════════════════${NC}"
echo ""
echo -e "API endpoint: ${YELLOW}http://localhost:8082/api/v1${NC}"
echo -e "Frontend proxy: ${YELLOW}http://localhost:5174${NC}"
echo -e "Process ID: ${YELLOW}$BACKEND_PID${NC}"
echo ""
echo -e "${BLUE}Environment Variables:${NC}"
echo -e "  DBCTL_DB_USER: ${YELLOW}$DBCTL_DB_USER${NC}"
echo -e "  DBCTL_ENCRYPTION_KEY: ${YELLOW}${DBCTL_ENCRYPTION_KEY:0:20}...${NC}"
echo -e "  HMAC_SECRET: ${YELLOW}$HMAC_SECRET${NC}"
echo ""
echo -e "${BLUE}Test endpoints:${NC}"
echo -e "  Health: ${YELLOW}curl -s http://localhost:8082/api/v1/health | jq .${NC}"
echo -e "  Clusters: ${YELLOW}curl -s -H 'X-API-Key: test-key' http://localhost:8082/api/v1/clusters | jq .${NC}"
echo ""
echo -e "${BLUE}To stop backend:${NC}"
echo -e "  ${YELLOW}pkill -f 'dbctld --config'${NC}"
echo ""
