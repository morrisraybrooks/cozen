#!/bin/bash

echo "Checking for JavaScript errors in the console..."
echo ""

# Download the HTML and all JS files
HTML_FILE="/tmp/cozen_test.html"
JS_DIR="/tmp/cozen_test_js"

mkdir -p "$JS_DIR"

# Download HTML
curl -s http://localhost:8080/console/ -o "$HTML_FILE"

# Download all JS files from the HTML
JS_FILES=$(grep -o 'src="/console/js/[^"]*"' "$HTML_FILE" | sed 's/src="//;s/"//')

for js_file in $JS_FILES; do
    echo "Downloading $js_file..."
    curl -s "http://localhost:8080/$js_file" -o "$JS_DIR/$(basename $js_file)"
done

echo ""
echo "Checking for syntax errors in JavaScript files..."
echo ""

# Check each JS file for basic syntax
for js_file in "$JS_DIR"/*.js; do
    filename=$(basename "$js_file")
    echo "Checking $filename..."
    
    # Check for common issues
    if grep -q "^use strict" "$js_file"; then
        echo "  - Has 'use strict'"
    fi
    
    # Check for missing semicolons (not errors but potential issues)
    # We won't check this as it's too noisy
    
    # Check for undefined variables
    # This is hard to do without actually running the code
    
    # Just check if the file is valid JSON-like structure
    if [ -s "$js_file" ]; then
        echo "  ✓ File exists and is not empty"
    else
        echo "  ✗ File is empty"
    fi
done

echo ""
echo "Creating a simple test HTML that loads the JS files..."

# Create a minimal test HTML
cat > /tmp/cozen_simple_test.html << 'TESTEOF'
<!DOCTYPE html>
<html>
<head>
    <title>Cozen JS Test</title>
    <script>
        window.onerror = function(message, source, lineno, colno, error) {
            document.body.innerHTML += '<p style="color:red">ERROR: ' + message + ' at ' + source + ':' + lineno + '</p>';
            console.error(message, source, lineno, colno, error);
            return true;
        };
        
        window.onunhandledrejection = function(event) {
            document.body.innerHTML += '<p style="color:red">UNHANDLED: ' + event.reason + '</p>';
            console.error('Unhandled rejection:', event.reason);
        };
    </script>
</head>
<body>
    <h1>Cozen JavaScript Test</h1>
    <p id="status">Loading...</p>
    <div id="output"></div>
    
    <script src="http://localhost:8080/console/js/api.js"></script>
    <script>
        if (window.cozenAPI) {
            document.getElementById('status').textContent = '✓ CozenAPI loaded';
            document.getElementById('output').innerHTML += '<p>CozenAPI is available</p>';
        } else {
            document.getElementById('status').textContent = '✗ CozenAPI not loaded';
            document.getElementById('output').innerHTML += '<p style="color:red">CozenAPI failed to load</p>';
        }
    </script>
</body>
</html>
TESTEOF

echo "Test HTML created at /tmp/cozen_simple_test.html"
echo ""
echo "To test manually:"
echo "  1. Open /tmp/cozen_simple_test.html in a browser"
echo "  2. Check if it says '✓ CozenAPI loaded'"
echo "  3. If it says '✗ CozenAPI not loaded', there's an error"
echo ""
echo "Alternatively, open browser console to see any errors."
