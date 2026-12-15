#!/bin/bash

echo "=========================================="
echo "Cozen Console Diagnostic"
echo "=========================================="
echo ""

# Check if server is running
echo "1. Checking server status..."
if ss -tlnp | grep -q 8080; then
    echo "   ✓ Server is running on port 8080"
else
    echo "   ✗ Server is NOT running on port 8080"
    exit 1
fi

# Check if health endpoint works
echo ""
echo "2. Testing health endpoint..."
HEALTH=$(curl -s http://localhost:8080/api/health 2>&1)
if echo "$HEALTH" | grep -q '"status": "ok"'; then
    echo "   ✓ Health endpoint: OK"
else
    echo "   ✗ Health endpoint: FAILED"
    echo "   Response: $HEALTH"
fi

# Check if login works
echo ""
echo "3. Testing login..."
LOGIN=$(curl -s -X POST http://localhost:8080/api/auth/login \
    -H "Content-Type: application/json" \
    -d '{"username":"admin","password":"admin"}' 2>&1)
if echo "$LOGIN" | grep -q 'access_token'; then
    echo "   ✓ Login: SUCCESS"
    TOKEN=$(echo "$LOGIN" | jq -r '.access_token' 2>/dev/null)
else
    echo "   ✗ Login: FAILED"
    echo "   Response: $LOGIN"
fi

# Check if static files are served
echo ""
echo "4. Testing static files..."
for file in "console/index.html" "console/js/api.js" "console/js/app.js" "console/css/styles.css"; do
    STATUS=$(curl -s -o /dev/null -w "%{http_code}" http://localhost:8080/$file 2>&1)
    if [ "$STATUS" = "200" ]; then
        echo "   ✓ /$file: OK"
    else
        echo "   ✗ /$file: HTTP $STATUS"
    fi
done

# Check if CORS headers are present
echo ""
echo "5. Testing CORS headers..."
CORS=$(curl -s -i -H "Origin: http://localhost:8080" http://localhost:8080/api/health 2>&1 | grep -i "access-control")
if echo "$CORS" | grep -q "Access-Control-Allow-Origin"; then
    echo "   ✓ CORS headers present"
    echo "$CORS" | sed 's/^/     /'
else
    echo "   ✗ CORS headers missing"
fi

# Check if OPTIONS preflight works
echo ""
echo "6. Testing OPTIONS preflight..."
OPTIONS=$(curl -s -i -X OPTIONS -H "Origin: http://localhost:8080" -H "Access-Control-Request-Method: POST" http://localhost:8080/api/auth/login 2>&1)
if echo "$OPTIONS" | grep -q "204 No Content"; then
    echo "   ✓ OPTIONS preflight: OK"
else
    STATUS=$(echo "$OPTIONS" | grep "HTTP" | head -1)
    echo "   ✗ OPTIONS preflight: $STATUS"
fi

# Check if JavaScript files contain expected code
echo ""
echo "7. Checking JavaScript files..."
API_JS=$(curl -s http://localhost:8080/console/js/api.js 2>&1)
if echo "$API_JS" | grep -q "class CozenAPI"; then
    echo "   ✓ api.js: Contains CozenAPI class"
else
    echo "   ✗ api.js: Missing CozenAPI class"
fi

if echo "$API_JS" | grep -q "window.cozenAPI"; then
    echo "   ✓ api.js: Creates window.cozenAPI"
else
    echo "   ✗ api.js: Missing window.cozenAPI creation"
fi

APP_JS=$(curl -s http://localhost:8080/console/js/app.js 2>&1)
if echo "$APP_JS" | grep -q "class CozenApp"; then
    echo "   ✓ app.js: Contains CozenApp class"
else
    echo "   ✗ app.js: Missing CozenApp class"
fi

if echo "$APP_JS" | grep -q "showLoading\|hideLoading"; then
    echo "   ✓ app.js: Contains loading methods"
else
    echo "   ✗ app.js: Missing loading methods"
fi

# Check if CSS contains loading styles
echo ""
echo "8. Checking CSS files..."
CSS=$(curl -s http://localhost:8080/console/css/styles.css 2>&1)
if echo "$CSS" | grep -q "loading-spinner"; then
    echo "   ✓ styles.css: Contains loading-spinner"
else
    echo "   ✗ styles.css: Missing loading-spinner"
fi

if echo "$CSS" | grep -q "@keyframes spin"; then
    echo "   ✓ styles.css: Contains spin animation"
else
    echo "   ✗ styles.css: Missing spin animation"
fi

# Check if HTML contains loading overlay
echo ""
echo "9. Checking HTML..."
HTML=$(curl -s http://localhost:8080/console/ 2>&1)
if echo "$HTML" | grep -q "loading-overlay"; then
    echo "   ✓ index.html: Contains loading-overlay"
else
    echo "   ✗ index.html: Missing loading-overlay"
fi

# Check if all required page JS files exist
echo ""
echo "10. Checking page-specific JS files..."
for page in "dashboard" "agents" "proxy" "captures" "chat" "pool" "targets"; do
    if [ -f "/home/morris/cozen/web/console/js/pages/${page}.js" ]; then
        echo "   ✓ pages/${page}.js: Exists"
    else
        echo "   ✗ pages/${page}.js: Missing"
    fi
done

# Check if page JS files are being served
echo ""
echo "11. Checking if page JS files are served..."
for page in "dashboard" "agents" "proxy" "captures" "chat" "pool" "targets"; do
    STATUS=$(curl -s -o /dev/null -w "%{http_code}" http://localhost:8080/console/js/pages/${page}.js 2>&1)
    if [ "$STATUS" = "200" ]; then
        echo "   ✓ pages/${page}.js: Served"
    else
        echo "   ✗ pages/${page}.js: HTTP $STATUS"
    fi
done

echo ""
echo "=========================================="
echo "Diagnostic complete!"
echo ""
echo "If everything shows ✓, the page should work."
echo "If there are ✗ marks, check those specific issues."
echo ""
echo "To test manually:"
echo "  1. Open http://localhost:8080/console/ in a browser"
echo "  2. Open browser developer tools (F12)"
echo "  3. Check the Console tab for errors"
echo "  4. Check the Network tab for failed requests"
echo "=========================================="
