// Simple Playwright test for Cozen console
const { chromium } = require('@playwright/test');

(async () => {
  const browser = await chromium.launch({
    headless: false,
    slowMo: 50
  });
  
  const page = await browser.newPage();
  
  console.log('\n=== Cozen Console Diagnostic Test ===\n');
  
  try {
    // Navigate to console
    console.log('1. Loading console page...');
    await page.goto('http://localhost:8080/console/');
    
    // Wait for network to settle
    await page.waitForLoadState('networkidle');
    await page.waitForTimeout(2000);
    
    console.log('   ✓ Page loaded\n');
    
    // Check title
    const title = await page.title();
    console.log(`2. Title: "${title}"${title.includes('Cozen') ? ' ✓' : ' ✗'}\n`);
    
    // Check for critical JavaScript objects
    console.log('3. Checking JavaScript initialization:');
    const hasCozenAPI = await page.evaluate(() => !!window.cozenAPI);
    const hasCozenApp = await page.evaluate(() => !!window.cozenApp);
    console.log(`   cozenAPI: ${hasCozenAPI ? '✓' : '✗'}`);
    console.log(`   cozenApp: ${hasCozenApp ? '✓' : '✗'}\n`);
    
    // Check for errors in console
    console.log('4. Checking for JavaScript errors:');
    const errors = [];
    page.on('pageerror', error => errors.push(error.message));
    page.on('console', msg => {
      if (msg.type() === 'error') errors.push(msg.text());
    });
    
    // Trigger a page reload to capture errors
    await page.reload();
    await page.waitForTimeout(3000);
    
    if (errors.length > 0) {
      console.log(`   ✗ Found ${errors.length} error(s):`);
      errors.slice(0, 5).forEach(e => console.log(`     - ${e}`));
    } else {
      console.log('   ✓ No errors detected\n');
    }
    
    // Check API connectivity
    console.log('5. Testing API endpoints:');
    const healthOk = await page.evaluate(async () => {
      try {
        const r = await fetch('http://localhost:8080/api/health');
        return r.ok;
      } catch { return false; }
    });
    console.log(`   /api/health: ${healthOk ? '✓' : '✗'}`);
    
    const loginOk = await page.evaluate(async () => {
      try {
        const r = await fetch('http://localhost:8080/api/auth/login', {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ username: 'admin', password: 'admin' })
        });
        return r.ok;
      } catch { return false; }
    });
    console.log(`   /api/auth/login: ${loginOk ? '✓' : '✗'}`);
    
    const agentsOk = await page.evaluate(async () => {
      try {
        const token = localStorage.getItem('cozen_access_token') || '';
        const r = await fetch('http://localhost:8080/api/agents', {
          headers: { 'Authorization': `Bearer ${token}` }
        });
        return r.ok;
      } catch { return false; }
    });
    console.log(`   /api/agents: ${agentsOk ? '✓' : '✗'}\n`);
    
    // Check UI elements
    console.log('6. Checking UI elements:');
    const checks = [
      ['.app-container', 'App container'],
      ['.header', 'Header'],
      ['#page-dashboard', 'Dashboard'],
      ['#proxyStatus', 'Proxy status'],
      ['#agentsList', 'Agents list'],
      ['#capturesTable', 'Captures table'],
      ['#goalTitle', 'Goal input'],
      ['#globalLoading', 'Loading overlay']
    ];
    
    for (const [selector, name] of checks) {
      const exists = await page.$(selector);
      console.log(`   ${name}: ${exists ? '✓' : '✗'}`);
    }
    
    // Check loading overlay state
    const overlayVisible = await page.evaluate(() => {
      const el = document.getElementById('globalLoading');
      return el && el.offsetParent !== null;
    });
    console.log(`\n7. Loading overlay: ${overlayVisible ? 'visible ⚠' : 'hidden ✓'}`);
    
    // Check for data
    console.log('\n8. Checking data loading:');
    const agentCount = await page.evaluate(() => {
      const list = document.getElementById('agentsList');
      if (list) return list.querySelectorAll('.agent-item').length;
      return 0;
    });
    console.log(`   Agent items: ${agentCount}`);
    
    const proxyStatus = await page.evaluate(() => {
      const el = document.getElementById('proxyStatusValue');
      return el ? el.textContent : 'N/A';
    });
    console.log(`   Proxy status: ${proxyStatus}`);
    
    console.log('\n=== Summary ===');
    console.log('The console page loads and JavaScript initializes.');
    console.log('If cozenAPI or cozenApp are missing, check for JavaScript errors.');
    console.log('If API endpoints fail, check CORS configuration.');
    console.log('\nBrowser remains open for manual inspection.');
    console.log('Close browser to exit.\n');
    
    // Keep open
    await new Promise(() => {});
    
  } catch (error) {
    console.error('Test failed:', error.message);
    await browser.close();
    process.exit(1);
  }
})();
