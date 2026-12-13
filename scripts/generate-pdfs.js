#!/usr/bin/env node

/**
 * Cozen Documentation to PDF Converter
 * 
 * This script converts all markdown documentation files to PDF format.
 * 
 * Requirements:
 *   - Node.js (v14+)
 *   - npm install markdown-pdf
 * 
 * Usage:
 *   node scripts/generate-pdfs.js
 *   
 *   OR
 *   
 *   npm install -g markdown-pdf
 *   markdown-pdf README.md -o README.pdf
 */

const fs = require('fs');
const path = require('path');
const { execSync } = require('child_process');

// Markdown files to convert
const markdownFiles = [
    'README.md',
    'SETUP.md',
    'DEPLOYMENT.md',
    'BUILD_NOTES.md',
    'COMPLETE_SUMMARY.md',
    'AUTHENTICATION_SUMMARY.md',
    'PLUGIN_SYSTEM_SUMMARY.md',
    'GIT_PUSH_INSTRUCTIONS.md',
    'PUSH_NOW.md',
    'k8s/README.md',
    'PHASE8_PROGRESS.md',
    'PHASE8_AUTH_PROGRESS.md',
    'PLUGIN_SYSTEM_SUMMARY.md'
];

// PDF output directory
const pdfDir = path.join(__dirname, '..', 'docs', 'pdf');

console.log('='.repeat(70));
console.log('   Cozen - Documentation to PDF Converter');
console.log('='.repeat(70));
console.log();

// Check if markdown-pdf is installed
try {
    execSync('markdown-pdf --version', { stdio: 'pipe' });
    console.log('✅ markdown-pdf is installed');
} catch (error) {
    console.log('❌ markdown-pdf is not installed');
    console.log();
    console.log('To install markdown-pdf:');
    console.log('  npm install -g markdown-pdf');
    console.log();
    console.log('Alternatively, you can use pandoc:');
    console.log('  apt-get install pandoc texlive-xetex');
    console.log();
    process.exit(1);
}

// Create PDF directory if it doesn't exist
if (!fs.existsSync(pdfDir)) {
    fs.mkdirSync(pdfDir, { recursive: true });
    console.log(`✅ Created PDF directory: ${pdfDir}`);
} else {
    console.log(`✅ PDF directory exists: ${pdfDir}`);
}

console.log();

// Convert each markdown file
let convertedCount = 0;
let failedCount = 0;

for (const mdFile of markdownFiles) {
    const mdPath = path.join(__dirname, '..', mdFile);
    
    // Check if file exists
    if (!fs.existsSync(mdPath)) {
        console.log(`⚠️  File not found: ${mdFile}`);
        continue;
    }
    
    const pdfFile = path.basename(mdFile, '.md') + '.pdf';
    const pdfPath = path.join(pdfDir, pdfFile);
    
    try {
        console.log(`Converting: ${mdFile} → ${pdfFile}...`);
        
        // Use markdown-pdf to convert
        execSync(`markdown-pdf ${mdPath} -o ${pdfPath}`, { 
            stdio: 'inherit',
            cwd: path.join(__dirname, '..')
        });
        
        if (fs.existsSync(pdfPath)) {
            console.log(`✅ Created: ${pdfPath}`);
            convertedCount++;
        } else {
            console.log(`❌ Failed to create: ${pdfPath}`);
            failedCount++;
        }
    } catch (error) {
        console.log(`❌ Error converting ${mdFile}: ${error.message}`);
        failedCount++;
    }
    
    console.log();
}

console.log('='.repeat(70));
console.log(`Summary:`);
console.log(`  ✅ Successfully converted: ${convertedCount} files`);
console.log(`  ❌ Failed: ${failedCount} files`);
console.log(`  📁 Output directory: ${pdfDir}`);
console.log('='.repeat(70));
console.log();

// Update .gitignore to include PDFs
const gitignorePath = path.join(__dirname, '..', '.gitignore');
let gitignoreContent = fs.existsSync(gitignorePath) ? fs.readFileSync(gitignorePath, 'utf8') : '';

if (!gitignoreContent.includes('docs/pdf')) {
    gitignoreContent += '\n\n# PDF documentation\ndocs/pdf/\n';
    fs.writeFileSync(gitignorePath, gitignoreContent);
    console.log('✅ Updated .gitignore to exclude PDF files');
}

console.log();
console.log('To add PDFs to git (if you want to track them):');
console.log(`  git add docs/pdf/*.pdf`);
console.log(`  git commit -m "Add PDF documentation"`);
console.log(`  git push`);
console.log();
