#!/usr/bin/env python3
"""
Comprehensive API test script with HMAC-SHA256 signing for all DBA endpoints.
Tests all new variables, process list, schema, slow query, and replication features.
"""

import requests
import hashlib
import hmac
import base64
import json
import sys
from datetime import datetime
from typing import Optional, Dict, Any

class DBCTLTester:
    def __init__(self, base_url: str = "http://localhost:8081/api/v1",
                 api_key: str = "test-key",
                 hmac_secret: str = "test-secret",
                 cluster: str = "production",
                 node: str = "db-primary"):
        self.base_url = base_url
        self.api_key = api_key
        self.hmac_secret = hmac_secret
        self.cluster = cluster
        self.node = node
        self.session = requests.Session()
        self.passed = 0
        self.failed = 0

    def sign_request(self, method: str, path: str, body: str = "", timestamp: Optional[str] = None) -> Dict[str, str]:
        """Generate HMAC-SHA256 signature for request."""
        if not timestamp:
            timestamp = datetime.utcnow().isoformat() + "Z"

        message = f"{method}\n{path}\n{body}\n{timestamp}"
        signature = hmac.new(
            self.hmac_secret.encode(),
            message.encode(),
            hashlib.sha256
        ).digest()

        return {
            "X-API-Key": self.api_key,
            "X-Signature": base64.b64encode(signature).decode(),
            "X-Timestamp": timestamp,
            "Content-Type": "application/json"
        }

    def test(self, method: str, endpoint: str, description: str,
             body: Optional[Dict[str, Any]] = None, expect_status: int = 200) -> bool:
        """Test a single API endpoint."""
        url = self.base_url + endpoint
        body_str = json.dumps(body) if body else ""

        print(f"\n{'='*60}")
        print(f"Test: {description}")
        print(f"Method: {method} {endpoint}")

        try:
            if method == "GET":
                headers = {"X-API-Key": self.api_key}
                response = self.session.get(url, headers=headers, timeout=10)
            else:
                headers = self.sign_request(method, endpoint, body_str)
                response = self.session.request(method, url, headers=headers, data=body_str, timeout=10)

            print(f"Status: {response.status_code} (expected {expect_status})")

            # Try to parse JSON response
            try:
                data = response.json()
                print(f"Response preview: {json.dumps(data)[:200]}...")
            except:
                print(f"Response: {response.text[:200]}")

            if response.status_code == expect_status:
                print(f"✓ PASSED")
                self.passed += 1
                return True
            else:
                print(f"✗ FAILED (status mismatch)")
                self.failed += 1
                return False

        except Exception as e:
            print(f"✗ FAILED (exception: {str(e)})")
            self.failed += 1
            return False

    def run_all_tests(self):
        """Run all test cases."""
        print("\n" + "="*60)
        print("DBCTL DBA Features - Comprehensive API Test Suite")
        print("="*60)

        # Variables Management
        print("\n\n>>> SECTION 1: VARIABLES MANAGEMENT")
        self.test("GET", f"/clusters/{self.cluster}/nodes/{self.node}/variables",
                 "Get all global variables")
        self.test("GET", f"/clusters/{self.cluster}/nodes/{self.node}/variables/history",
                 "Get variable change history")
        self.test("POST", f"/clusters/{self.cluster}/nodes/{self.node}/variables",
                 "Set a MySQL global variable",
                 {"variable_name": "max_connections", "new_value": "2000"},
                 expect_status=200)

        # Process Management
        print("\n\n>>> SECTION 2: PROCESS MANAGEMENT")
        self.test("GET", f"/clusters/{self.cluster}/nodes/{self.node}/processlist",
                 "Get current process list")
        self.test("POST", f"/clusters/{self.cluster}/nodes/{self.node}/processlist/999/kill",
                 "Kill a process (will fail, testing endpoint)",
                 {"kill_type": "connection"},
                 expect_status=200)

        # Schema Browser
        print("\n\n>>> SECTION 3: SCHEMA BROWSER")
        self.test("GET", f"/clusters/{self.cluster}/nodes/{self.node}/schemas",
                 "List all schemas")
        self.test("GET", f"/clusters/{self.cluster}/nodes/{self.node}/schemas/mysql/tables",
                 "List tables in mysql schema")
        self.test("GET", f"/clusters/{self.cluster}/nodes/{self.node}/schemas/mysql/tables/user/indexes",
                 "Get indexes for mysql.user table")
        self.test("GET", f"/clusters/{self.cluster}/nodes/{self.node}/schemas/mysql/tables/user/ddl",
                 "Get CREATE TABLE for mysql.user")

        # Slow Query Analysis
        print("\n\n>>> SECTION 4: SLOW QUERY ANALYSIS")
        self.test("GET", f"/clusters/{self.cluster}/nodes/{self.node}/slow-queries",
                 "Get slow query digests from performance_schema")
        self.test("POST", f"/clusters/{self.cluster}/nodes/{self.node}/slow-queries/snapshot",
                 "Take a slow query snapshot")
        self.test("GET", f"/clusters/{self.cluster}/slow-queries/history?hours=24",
                 "Get slow query history (last 24 hours)")

        # InnoDB Status
        print("\n\n>>> SECTION 5: INNODB STATUS")
        self.test("GET", f"/clusters/{self.cluster}/nodes/{self.node}/innodb-status",
                 "Get InnoDB engine status")

        # User Management
        print("\n\n>>> SECTION 6: USER MANAGEMENT")
        self.test("GET", f"/clusters/{self.cluster}/users",
                 "List all MySQL users")
        self.test("PUT", f"/clusters/{self.cluster}/users/testuser/password",
                 "Change user password",
                 {"host": "%", "new_password": "newpass123"},
                 expect_status=200)

        # Replication Management
        print("\n\n>>> SECTION 7: REPLICATION CONFIGURATION")
        self.test("POST", f"/clusters/{self.cluster}/nodes/{self.node}/replication/delay",
                 "Set replication delay",
                 {"delay_seconds": 5},
                 expect_status=200)
        self.test("POST", f"/clusters/{self.cluster}/nodes/{self.node}/replication/stop",
                 "Stop replication",
                 {},
                 expect_status=200)
        self.test("POST", f"/clusters/{self.cluster}/nodes/{self.node}/replication/start",
                 "Start replication",
                 {},
                 expect_status=200)

        # Node Actions
        print("\n\n>>> SECTION 8: NODE ACTIONS")
        self.test("POST", f"/clusters/{self.cluster}/nodes/{self.node}/action",
                 "Set node to maintenance mode",
                 {"action": "maintenance"},
                 expect_status=200)
        self.test("POST", f"/clusters/{self.cluster}/nodes/{self.node}/action",
                 "Remove node from maintenance",
                 {"action": "unmaintenance"},
                 expect_status=200)

        # Audit Log
        print("\n\n>>> SECTION 9: AUDIT LOG")
        self.test("GET", "/audit/log",
                 "Get all audit log entries")

        # Summary
        print("\n\n" + "="*60)
        print(f"TEST SUMMARY")
        print("="*60)
        print(f"Passed: {self.passed}")
        print(f"Failed: {self.failed}")
        print(f"Total:  {self.passed + self.failed}")
        print("="*60 + "\n")

        return self.failed == 0

if __name__ == "__main__":
    import argparse

    parser = argparse.ArgumentParser(description="DBCTL API Test Suite")
    parser.add_argument("--base-url", default="http://localhost:8081/api/v1", help="API base URL")
    parser.add_argument("--api-key", default="test-key", help="API key")
    parser.add_argument("--hmac-secret", default="test-secret", help="HMAC secret")
    parser.add_argument("--cluster", default="production", help="Cluster name")
    parser.add_argument("--node", default="db-primary", help="Node hostname")

    args = parser.parse_args()

    tester = DBCTLTester(
        base_url=args.base_url,
        api_key=args.api_key,
        hmac_secret=args.hmac_secret,
        cluster=args.cluster,
        node=args.node
    )

    success = tester.run_all_tests()
    sys.exit(0 if success else 1)
