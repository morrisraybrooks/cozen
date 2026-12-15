// Playwright test for Cozen console
const { chromium } = require('playwright');

(async () => {
  // Launch browser
  const browser = await chromium.launch({
    headless: false, // Run in non-headless mode so we can see what's happening
    slowMo: 100, // Slow down by 100ms for visibility
    args: ['--no-sandbox', '--disable-setuid-sandbox']
  });
  
  const context = await browser.newContext();
  const page = await context.newPage();
  
  console.log('\n=== Cozen Console Playwright Test ===\n');
  
  try {
    // 1. Navigate to the console
    console.log('1. Navigating to http://localhost:8080/console/...');
    await page.goto('http://localhost:8080/console/');
    await page.waitForLoadState('networkidle');
    
    // Wait a bit for initial load
    await page.waitForTimeout(3000);
    
    console.log('   ✓ Page loaded');
    
    // 2. Check page title
    const title = await page.title();
    console.log(`2. Page title: "${title}"`);
    if (!title.includes('Cozen')) {
      console.log('   ✗ Title does not contain "Cozen"');
    } else {
      console.log('   ✓ Title is correct');
    }
    
    // 3. Check for loading overlay (should be hidden after load)
    console.log('\n3. Checking loading overlay...');
    const loadingOverlay = await page.$('#globalLoading');
    if (loadingOverlay) {
      const isVisible = await loadingOverlay.isVisible();
      console.log(`   Loading overlay exists: ${isVisible ? 'visible' : 'hidden'}`);
      if (isVisible) {
        console.log('   ⚠ Loading overlay is still visible (might be loading)');
      } else {
        console.log('   ✓ Loading overlay is hidden');
      }
    } else {
      console.log('   ✗ Loading overlay element not found');
    }
    
    // 4. Check for main content
    console.log('\n4. Checking main content...');
    const appContainer = await page.$('.app-container');
    if (appContainer) {
      console.log('   ✓ App container found');
    } else {
      console.log('   ✗ App container not found');
    }
    
    const header = await page.$('.header');
    if (header) {
      console.log('   ✓ Header found');
    } else {
      console.log('   ✗ Header not found');
    }
    
    const dashboard = await page.$('#page-dashboard');
    if (dashboard) {
      console.log('   ✓ Dashboard page found');
    } else {
      console.log('   ✗ Dashboard page not found');
    }
    
    // 5. Check for JavaScript errors
    console.log('\n5. Checking for JavaScript errors...');
    const errors = await page.evaluate(() => {
      return window.errorMessages || [];
    });
    
    // Check console errors
    const consoleErrors = await page.evaluate(() => {
      // This won't work directly, we need to listen to console events
      return [];
    });
    
    // Listen to console events
    page.on('console', msg => {
      if (msg.type() === 'error') {
        console.log(`   ✗ Console error: ${msg.text()}`);
      }
    });
    
    page.on('pageerror', error => {
      console.log(`   ✗ Page error: ${error.message}`);
    });
    
    // 6. Check if API is accessible
    console.log('\n6. Testing API endpoints...');
    
    // Test health endpoint
    try {
      const healthResponse = await page.evaluate(async () => {
        try {
          const response = await fetch('http://localhost:8080/api/health');
          return await response.json();
        } catch (e) {
          return { error: e.message };
        }
      });
      console.log(`   Health endpoint: ${JSON.stringify(healthResponse)}`);
      if (healthResponse.status === 'ok') {
        console.log('   ✓ Health endpoint working');
      } else {
        console.log('   ✗ Health endpoint failed');
      }
    } catch (e) {
      console.log(`   ✗ Health endpoint error: ${e.message}`);
    }
    
    // Test login
    try {
      const loginResponse = await page.evaluate(async () => {
        try {
          const response = await fetch('http://localhost:8080/api/auth/login', {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify({ username: 'admin', password: 'admin' })
          });
          return await response.json();
        } catch (e) {
          return { error: e.message };
        }
      });
      console.log(`   Login: ${loginResponse.access_token ? '✓ Success' : '✗ Failed'}`);
    } catch (e) {
      console.log(`   ✗ Login error: ${e.message}`);
    }
    
    // 7. Check if cozenAPI is defined
    console.log('\n7. Checking JavaScript objects...');
    const hasCozenAPI = await page.evaluate(() => {
      return typeof window.cozenAPI !== 'undefined';
    });
    console.log(`   window.cozenAPI: ${hasCozenAPI ? '✓ Defined' : '✗ Not defined'}`);
    
    const hasCozenApp = await page.evaluate(() => {
      return typeof window.cozenApp !== 'undefined';
    });
    console.log(`   window.cozenApp: ${hasCozenApp ? '✓ Defined' : '✗ Not defined'}`);
    
    // 8. Check for specific elements
    console.log('\n8. Checking UI elements...');
    
    const elements = [
      { selector: '.logo-text', name: 'Logo text' },
      { selector: '.nav-item', name: 'Navigation items' },
      { selector: '#proxyStatus', name: 'Proxy status' },
      { selector: '#agentsList', name: 'Agents list' },
      { selector: '#capturesTable', name: 'Captures table' },
      { selector: '#goalTitle', name: 'Goal title input' },
      { selector: '#chatMessages', name: 'Chat messages' },
      { selector: '#poolModels', name: 'Pool models' }
    ];
    
    for (const el of elements) {
      const found = await page.$(el.selector);
      console.log(`   ${el.name}: ${found ? '✓ Found' : '✗ Not found'}`);
    }
    
    // 9. Check for loading indicators in CSS
    console.log('\n9. Checking CSS loading classes...');
    const hasLoadingSpinner = await page.evaluate(() => {
      const styles = document.querySelectorAll('style, link[rel="stylesheet"]');
      for (const style of styles) {
        if (style.textContent && style.textContent.includes('loading-spinner')) {
          return true;
        }
      }
      return false;
    });
    console.log(`   Loading spinner CSS: ${hasLoadingSpinner ? '✓ Found' : '✗ Not found'}`);
    
    // 10. Check network requests
    console.log('\n10. Network requests analysis...');
    const requests = [];
    page.on('request', request => {
      requests.push({ url: request.url(), method: request.method() });
    });
    
    // Navigate to refresh the page
    await page.goto('http://localhost:8080/console/');
    await page.waitForTimeout(2000);
    
    console.log(`   Total requests: ${requests.length}`);
    const apiRequests = requests.filter(r => r.url.includes('/api/'));
    console.log(`   API requests: ${apiRequests.length}`);
    
    if (apiRequests.length > 0) {
      console.log('   API request URLs:');
      apiRequests.slice(0, 5).forEach(r => {
        console.log(`     - ${r.method} ${r.url}`);
      });
    }
    
    // 11. Check for any 404 errors
    console.log('\n11. Checking for 404 errors...');
    const failedRequests = [];
    page.on('requestfailed', request => {
      failedRequests.push({ url: request.url(), failure: request.failure() });
    });
    
    await page.goto('http://localhost:8080/console/');
    await page.waitForTimeout(2000);
    
    if (failedRequests.length > 0) {
      console.log(`   ✗ Found ${failedRequests.length} failed requests:`);
      failedRequests.forEach(r => {
        console.log(`     - ${r.url}: ${r.failure.errorText || r.failure}`);
      });
    } else {
      console.log('   ✓ No failed requests detected');
    }
    
    // 12. Check CORS headers
    console.log('\n12. Checking CORS headers...');
    const corsTest = await page.evaluate(async () => {
      try {
        const response = await fetch('http://localhost:8080/api/health', {
          headers: { 'Origin': 'http://localhost:8080' }
        });
        const headers = {};
        response.headers.forEach((value, name) => {
          headers[name.toLowerCase()] = value;
        });
        return {
          status: response.status,
          hasCors: 'access-control-allow-origin' in headers,
          corsOrigin: headers['access-control-allow-origin'],
          hasCredentials: 'access-control-allow-credentials' in headers,
          credentials: headers['access-control-allow-credentials']
        };
      } catch (e) {
        return { error: e.message };
      }
    });
    
    console.log(`   CORS headers:`);
    console.log(`     Status: ${corsTest.status}`);
    console.log(`     Allow-Origin: ${corsTest.hasCors ? corsTest.corsOrigin : 'Not present'}`);
    console.log(`     Allow-Credentials: ${corsTest.hasCredentials ? corsTest.credentials : 'Not present'}`);
    
    if (corsTest.hasCors && corsTest.corsOrigin === 'http://localhost:8080') {
      console.log('   ✓ CORS headers are correct');
    } else {
      console.log('   ✗ CORS headers are missing or incorrect');
    }
    
    // 13. Summary
    console.log('\n=== Test Summary ===\n');
    console.log('If you see this, the basic page structure is working.');
    console.log('Check the console output above for any errors or warnings.');
    console.log('\nThe browser window will remain open for manual inspection.');
    console.log('Close the browser window to exit the test.\n');
    
    // Keep browser open for inspection
    console.log('Keeping browser open for manual inspection...');
    console.log('Press Ctrl+C to exit.\n');
    
    // Wait indefinitely
    await new Promise(() => {});
    
  } catch (error) {
    console.error('\n✗ Test failed:', error);
    await browser.close();
    process.exit(1);
  }
})();
