#!/usr/bin/env python3
"""
Cozen Documentation to PDF Converter (Python Version)

This script converts markdown files to PDF using WeasyPrint or Pandoc.

Requirements:
    Option 1: pip install weasyprint
    Option 2: apt-get install pandoc texlive-xetex

Usage:
    python scripts/generate-pdfs-python.py
"""

import os
import subprocess
import sys
from pathlib import Path

# Markdown files to convert
MARKDOWN_FILES = [
    'README.md',
    'SETUP.md',
    'DEPLOYMENT.md',
    'BUILD_NOTES.md',
    'COMPLETE_SUMMARY.md',
    'AUTHENTICATION_SUMMARY.md',
    'PLUGIN_SYSTEM_SUMMARY.md',
    'GIT_PUSH_INSTRUCTIONS.md',
    'PUSH_NOW.md',
]

# Additional files in subdirectories
SUBDIRECTORY_FILES = {
    'k8s': ['README.md'],
}

# PDF output directory
PDF_DIR = Path('docs/pdf')

def check_tool_available(tool_name):
    """Check if a command line tool is available."""
    try:
        result = subprocess.run(
            [tool_name, '--version'],
            capture_output=True,
            text=True
        )
        return result.returncode == 0
    except FileNotFoundError:
        return False

def convert_with_weasyprint(md_path, pdf_path):
    """Convert markdown to PDF using WeasyPrint."""
    try:
        subprocess.run(
            ['weasyprint', str(md_path), str(pdf_path)],
            check=True,
            capture_output=True
        )
        return True
    except (subprocess.CalledProcessError, FileNotFoundError) as e:
        print(f"    ❌ WeasyPrint failed: {e}")
        return False

def convert_with_pandoc(md_path, pdf_path):
    """Convert markdown to PDF using Pandoc."""
    try:
        subprocess.run(
            ['pandoc', str(md_path), '-o', str(pdf_path), '--pdf-engine=xelatex'],
            check=True,
            capture_output=True
        )
        return True
    except (subprocess.CalledProcessError, FileNotFoundError) as e:
        print(f"    ❌ Pandoc failed: {e}")
        return False

def main():
    print('=' * 70)
    print('   Cozen - Documentation to PDF Converter (Python)')
    print('=' * 70)
    print()
    
    # Create PDF directory
    PDF_DIR.mkdir(parents=True, exist_ok=True)
    print(f"✅ Output directory: {PDF_DIR}")
    print()
    
    # Check which tools are available
    has_weasyprint = check_tool_available('weasyprint')
    has_pandoc = check_tool_available('pandoc')
    
    if not has_weasyprint and not has_pandoc:
        print('❌ No PDF conversion tools found!')
        print()
        print('Please install one of:')
        print('  - WeasyPrint: pip install weasyprint')
        print('  - Pandoc: apt-get install pandoc texlive-xetex')
        print()
        sys.exit(1)
    
    print('✅ Available tools:')
    if has_weasyprint:
        print('   - WeasyPrint')
    if has_pandoc:
        print('   - Pandoc')
    print()
    
    # Collect all files
    all_files = []
    
    # Root directory files
    for file in MARKDOWN_FILES:
        file_path = Path(file)
        if file_path.exists():
            all_files.append((file_path, PDF_DIR / f"{file_path.stem}.pdf"))
        else:
            print(f"⚠️  File not found: {file}")
    
    # Subdirectory files
    for subdir, files in SUBDIRECTORY_FILES.items():
        for file in files:
            file_path = Path(subdir) / file
            if file_path.exists():
                pdf_name = f"{subdir}_{file}".replace('/', '_')
                all_files.append((file_path, PDF_DIR / f"{pdf_name}"))
            else:
                print(f"⚠️  File not found: {file_path}")
    
    print()
    
    # Convert files
    converted = 0
    failed = 0
    
    for md_path, pdf_path in all_files:
        print(f"Converting: {md_path.name} → {pdf_path.name}...", end=' ')
        
        success = False
        
        # Try WeasyPrint first
        if has_weasyprint:
            success = convert_with_weasyprint(md_path, pdf_path)
            if success:
                print('✅')
                converted += 1
                continue
        
        # Try Pandoc
        if has_pandoc:
            success = convert_with_pandoc(md_path, pdf_path)
            if success:
                print('✅')
                converted += 1
                continue
        
        print('❌')
        failed += 1
    
    print()
    print('=' * 70)
    print(f'Summary:')
    print(f'  ✅ Successfully converted: {converted} files')
    print(f'  ❌ Failed: {failed} files')
    print(f'  📁 Output directory: {PDF_DIR}')
    print('=' * 70)
    print()
    
    # List generated PDFs
    pdf_files = list(PDF_DIR.glob('*.pdf'))
    if pdf_files:
        print('Generated PDF files:')
        for pdf in sorted(pdf_files):
            size = pdf.stat().st_size
            print(f'  • {pdf.name} ({size / 1024:.1f} KB)')
        print()
    
    # Instructions for adding to git
    print('To add PDFs to git:')
    print(f'  git add {PDF_DIR}/*.pdf')
    print('  git commit -m "Add PDF documentation"')
    print('  git push')
    print()

if __name__ == '__main__':
    main()
