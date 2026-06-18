# dbctl UI Testing Guide

Complete testing procedures for all UI components and functionality.

## Prerequisites

```bash
# Install Node.js 18+
node --version  # Should be v18.0.0 or higher
npm --version   # Should be 8+

# Install dependencies
cd frontend
npm install
```

---

## Part 1: Setup & Launch

### Start Development Environment

```bash
# Terminal 1: Start backend API
export DBCTL_REPLICATION_PASSWORD="demo_password"
export DBCTL_MANAGEMENT_PASSWORD="demo_password"
./dbctld --config config.yaml

# Terminal 2: Start frontend dev server
cd frontend
npm run dev
# Output: VITE v5.0.8 ready in 123 ms
#         ➜  Local:   http://localhost:5173/
```

Access the app: **http://localhost:5173**

---

## Part 2: Authentication Testing

### Test 1: Login Page Rendering
- [ ] Login page displays correctly
- [ ] "dbctl" logo visible
- [ ] "MySQL Cluster Control Panel" subtitle visible
- [ ] Username input field visible
- [ ] Password input field visible
- [ ] "Sign In" button visible
- [ ] Demo mode notice shows (blue box with instructions)
- [ ] Demo credentials info box shows

**Expected Result:** Professional login form with dark theme

### Test 2: Demo Authentication
- [ ] Enter username: "testuser"
- [ ] Enter password: "testpass"
- [ ] Click "Sign In" button
- [ ] Loading spinner appears briefly
- [ ] Redirected to dashboard
- [ ] User info shows in sidebar footer: "testuser • admin"

**Expected Result:** Successful login, redirected to main dashboard

### Test 3: Invalid Input Handling
- [ ] Try to login with empty username
- [ ] Error message appears: "Username and password are required"
- [ ] Stay on login page
- [ ] Try to login with empty password
- [ ] Same error appears

**Expected Result:** Form validation works

---

## Part 3: Main Dashboard Testing

### Test 4: Layout Components
- [ ] Sidebar visible on left (200px wide)
- [ ] Dark theme applied (background: #0f1117)
- [ ] Logo section visible at top
- [ ] "dbctl" and "Cluster Manager" text visible
- [ ] Main content area on right
- [ ] Top navigation bar visible
- [ ] Content area takes up remaining space

**Expected Result:** Clean two-column layout with proper styling

### Test 5: Sidebar - Cluster Selector
- [ ] Cluster list visible in sidebar
- [ ] Search box displays "Search clusters..."
- [ ] Demo info shows (can search by name)
- [ ] Clusters listed: "production" and "staging"
- [ ] Each cluster shows: name, node count, database count
- [ ] Click "production" cluster
  - Selected state shows (blue highlight, left border)
  - Page title changes to "production"
- [ ] Click "staging" cluster
  - Selection updates
  - Page title changes to "staging"

**Expected Result:** Cluster selection works, UI updates dynamically

### Test 6: Sidebar - User Info & Logout
- [ ] User info displays: "testuser • admin"
- [ ] Sign Out button visible in sidebar footer
- [ ] Click "Sign Out"
  - Redirected back to login page
  - Login form appears fresh
- [ ] Try logging in again (verify workflow)

**Expected Result:** Logout clears auth state and returns to login

---

## Part 4: Navigation & Views

### Test 7: Top Navigation Buttons
After logging in and selecting a cluster:
- [ ] "Dashboard" button visible
- [ ] "Nodes" button visible
- [ ] "Binlog" button visible
- [ ] "Query" button visible
- [ ] "Replication" button visible
- [ ] Click each button - active state highlights (blue background)
- [ ] Page title updates appropriately
- [ ] Content area updates for each view

**Expected Result:** Navigation works, buttons show active state

---

## Part 5: Dashboard View Testing

### Test 8: Dashboard - Status Cards
- [ ] 4 KPI cards visible in a row:
  - [ ] Master Uptime card (shows days)
  - [ ] Avg Lag card (shows seconds)
  - [ ] Connections card (shows count)
  - [ ] QPS card (shows queries/sec)
- [ ] Each card has:
  - [ ] Icon on right
  - [ ] Label (uppercase)
  - [ ] Large metric number
  - [ ] Subtitle below number

**Expected Result:** KPI cards display properly with icons and data

### Test 9: Dashboard - Health Gauge
- [ ] "Cluster Health" card visible below KPI cards
- [ ] Health percentage displays (e.g., "95%")
- [ ] Health bar shows (colored bar indicating percentage)
- [ ] Node info shows (e.g., "2/3 nodes healthy")

**Expected Result:** Health status displays with percentage and node count

### Test 10: Dashboard - Lag Timeline Chart
- [ ] "Replication Lag (24h)" chart visible
- [ ] Chart shows with X-axis (time) and Y-axis (lag seconds)
- [ ] Line chart renders with data points
- [ ] Chart is responsive to container size

**Expected Result:** Chart displays with proper axes and data visualization

### Test 11: Dashboard - Node Status Table
- [ ] Table titled "Node Status" visible
- [ ] Columns: Hostname, Role, Status, Lag, Version
- [ ] Rows display node information
- [ ] Role badges show: "Master" (blue) or "Replica" (gray)
- [ ] Status indicator shows: green dot = healthy, red dot = down
- [ ] Lag displays in seconds
- [ ] MySQL version displays

**Expected Result:** Table shows all nodes with proper styling

---

## Part 6: Node Management View

### Test 12: Node Management - Layout
- [ ] Search input for nodes visible
- [ ] Filter buttons visible: "All", "Master", "Replica"
- [ ] Node list table visible
- [ ] Table columns: Hostname, Address, Role, Status, IO Thread, SQL Thread, Lag, Actions

**Expected Result:** Node management interface loads

### Test 13: Node Management - Filtering
- [ ] Click "All" button (default) - shows all nodes
- [ ] Click "Master" button - filters to master only
- [ ] Click "Replica" button - filters to replicas only
- [ ] Enter text in search - filters by hostname

**Expected Result:** Filters work independently

### Test 14: Node Management - Node Details
- [ ] Row shows all columns with data
- [ ] Hover over rows - background highlights
- [ ] Status badges display correctly
- [ ] Click row (future: should show node details modal)

**Expected Result:** Node table is interactive

---

## Part 7: Binlog Viewer Testing

### Test 15: Binlog Viewer - Status Section
- [ ] "Binlog Status" card visible
- [ ] Shows Master Binlog File
- [ ] Shows Binlog Position
- [ ] Shows GTID
- [ ] Refresh button available (↻ icon)

**Expected Result:** Binlog status displays

### Test 16: Binlog Viewer - Replica Lag
- [ ] "Replica Lag by Node" section visible
- [ ] Shows node names
- [ ] Shows lag visualization (colored bar)
- [ ] Shows lag in seconds (e.g., "2s")
- [ ] Color indicates health (green < 5s, yellow < 10s, red >= 10s)

**Expected Result:** Replica lag visualization works

### Test 17: Binlog Viewer - Events Table
- [ ] "Recent Events" section visible
- [ ] Limit dropdown shows (10, 50, 100 options)
- [ ] Change limit - table updates
- [ ] Table shows columns: Timestamp, File, Position, Type, User, Database
- [ ] Events display with data

**Expected Result:** Events table displays with configurable limit

---

## Part 8: Query Executor Testing

### Test 18: Query Executor - Permissions Check
- [ ] Page loads without errors
- [ ] Shows message: "Only DBA and Admin roles can execute queries"
- [ ] Current role: "admin" (should see query executor)
- [ ] Shows node selection field
- [ ] Shows query mode radio buttons: "Whitelist Mode (Safe)" and "Free Form"

**Expected Result:** Query executor visible for admin/dba users

### Test 19: Query Executor - Whitelist Mode
- [ ] "Whitelist Mode" radio selected (default)
- [ ] Dropdown appears with predefined queries
- [ ] Options include: "show_users", "server_status", "process_list", etc.
- [ ] Select a query - query text populates in editor
- [ ] Query content shows in text area

**Expected Result:** Whitelist mode works, can select queries

### Test 20: Query Executor - Execution
- [ ] Select a node from dropdown
- [ ] Select or enter a query
- [ ] Set timeout (default 30 seconds)
- [ ] Click "Execute" button
- [ ] Button shows "Executing..." with spinner briefly
- [ ] Results display in table below

**Expected Result:** Query execution flow works

---

## Part 9: Replication Panel Testing

### Test 21: Replication Panel - Candidate Selection
- [ ] "Change Master / Failover" card visible
- [ ] New Master selection dropdown shows
- [ ] Shows "Auto-select (recommended)" option
- [ ] Shows eligible candidates with scores

**Expected Result:** Candidate list displays

### Test 22: Replication Panel - Options
- [ ] Checkboxes visible:
  - [ ] "Skip master check"
  - [ ] "Allow backup nodes"
- [ ] Can toggle each option
- [ ] Options stay selected when toggled

**Expected Result:** Options are interactive

### Test 23: Replication Panel - Actions
- [ ] "▶ Dry Run" button visible
- [ ] "⚡ Execute Change Master" button visible (red, danger style)
- [ ] Click Dry Run button
  - Shows loading state
  - Returns job ID (e.g., "Job started: job-000001")
  - Shows success toast: "Check the Jobs tab"
- [ ] Clicking Execute shows confirmation dialog
  - Must confirm before proceeding
  - If confirmed, starts job

**Expected Result:** Failover workflow is complete and safe

---

## Part 10: Error Handling & Edge Cases

### Test 24: Navigation Errors
- [ ] Select cluster without nodes (if available)
  - Dashboard should handle gracefully
  - No JavaScript errors in console
- [ ] Switch clusters quickly
  - No race conditions
  - UI updates correctly

**Expected Result:** Robust navigation

### Test 25: Loading States
- [ ] Click refresh button on any page
- [ ] Loading spinner appears while data fetches
- [ ] Spinner clears when data arrives
- [ ] No flickering

**Expected Result:** Loading states provide feedback

### Test 26: Browser Console
- [ ] Open browser DevTools (F12)
- [ ] Go to Console tab
- [ ] Perform all above actions
- [ ] **No red errors** should appear
- [ ] **No warnings** about missing dependencies

**Expected Result:** Clean console, no errors

---

## Part 11: Responsive Design Testing

### Test 27: Responsive Layout
- [ ] Open DevTools (F12)
- [ ] Toggle "Device Toolbar" for responsive view
- [ ] Test at mobile sizes (375px, 768px)
  - [ ] Layout should adjust
  - [ ] Sidebar may collapse
  - [ ] Text should remain readable
  - [ ] Buttons should be clickable
- [ ] Test at tablet (768px-1024px)
- [ ] Test at desktop (1440px+)

**Expected Result:** Responsive design works across breakpoints

---

## Part 12: Theme & Styling

### Test 28: Dark Theme
- [ ] Verify color scheme throughout app:
  - [ ] Background: dark (#0f1117)
  - [ ] Surface: slightly lighter (#1a1d27)
  - [ ] Text: light gray (#e2e8f0)
  - [ ] Accent: blue (#4f8ef7)
  - [ ] Success: green (#22c55e)
  - [ ] Warning: yellow (#f59e0b)
  - [ ] Danger: red (#ef4444)

**Expected Result:** Consistent dark theme throughout

### Test 29: Component Styling
- [ ] Buttons have hover effects
- [ ] Input fields have focus states
- [ ] Cards have borders and shadows
- [ ] Tables have alternating row colors
- [ ] Typography is consistent

**Expected Result:** Professional, polished UI

---

## Part 13: Performance Testing

### Test 30: Load Performance
- [ ] Open DevTools > Network tab
- [ ] Reload page with cluster selected
- [ ] Check request sizes
  - [ ] HTML: < 50KB
  - [ ] JavaScript bundle: < 200KB gzipped
- [ ] Check load time: < 3 seconds total

**Expected Result:** Fast load times

### Test 31: Interaction Performance
- [ ] Click buttons - immediate response (< 100ms)
- [ ] Type in search - instant filtering
- [ ] Switch tabs - smooth transition
- [ ] No lag during interactions

**Expected Result:** Responsive interactions

---

## Summary Checklist

### Critical Features (Must Pass)
- [ ] Login/logout works
- [ ] Cluster selection works
- [ ] Dashboard displays correctly
- [ ] Navigation between tabs works
- [ ] No console errors

### Important Features
- [ ] Node management filtering works
- [ ] Binlog viewer displays data
- [ ] Query executor executes safely
- [ ] Replication failover workflow works
- [ ] Responsive design works

### Nice-to-Have
- [ ] Smooth animations
- [ ] Fast load times
- [ ] Polished styling

---

## Testing with Docker Compose

For full end-to-end testing:

```bash
# Terminal 1: Start Docker stack
docker-compose up -d

# Terminal 2: Start frontend dev
cd frontend
npm run dev

# Access application:
# - Frontend: http://localhost:5173
# - API: http://localhost:8081/api/v1
# - Direct nginx: http://localhost
```

---

## Reporting Issues

When you find a bug, document:
1. **Steps to reproduce**
2. **Expected behavior**
3. **Actual behavior**
4. **Console errors** (if any)
5. **Browser/OS** (e.g., Chrome 120 on macOS)

---

## Test Results Template

```
# UI Testing Results - [DATE]

## Summary
- ✅ Login/Logout: PASS
- ✅ Dashboard: PASS
- ❌ Query Executor: FAIL (reason)
- ⚠️  Performance: SLOW (reason)

## Detailed Results
[List test results]

## Issues Found
[List any bugs]

## Recommendations
[Any improvements]
```

---

**Last Updated**: May 29, 2024  
**Status**: Testing Guide Complete ✅
