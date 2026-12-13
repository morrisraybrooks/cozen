#!/bin/bash

# Cozen Documentation to PDF Converter
# This script converts all markdown files to PDF format
# It tries multiple methods until one works

set -e

echo "=================================================="
echo "   Cozen - Documentation to PDF Converter"
echo "=================================================="
echo ""

# Create output directory
mkdir -p docs/pdf
echo "✅ Created output directory: docs/pdf/"
echo ""

# List of files to convert
FILES=(
  README.md
  SETUP.md
  DEPLOYMENT.md
  BUILD_NOTES.md
  COMPLETE_SUMMARY.md
  AUTHENTICATION_SUMMARY.md
  PLUGIN_SYSTEM_SUMMARY.md
  GIT_PUSH_INSTRUCTIONS.md
  PUSH_NOW.md
)

# Function to convert with markdown-pdf
convert_with_markdown_pdf() {
  echo "Using markdown-pdf..."
  for file in "${FILES[@]}"; do
    if [ -f "$file" ]; then
      echo "  Converting: $file"
      markdown-pdf "$file" -o "docs/pdf/${file%.md}.pdf" || return 1
    fi
  done
  return 0
}

# Function to convert with pandoc
convert_with_pandoc() {
  echo "Using pandoc..."
  for file in "${FILES[@]}"; do
    if [ -f "$file" ]; then
      echo "  Converting: $file"
      pandoc "$file" -o "docs/pdf/${file%.md}.pdf" --pdf-engine=xelatex || return 1
    fi
  done
  return 0
}

# Function to convert with weasyprint
convert_with_weasyprint() {
  echo "Using weasyprint..."
  for file in "${FILES[@]}"; do
    if [ -f "$file" ]; then
      echo "  Converting: $file"
      weasyprint "$file" "docs/pdf/${file%.md}.pdf" || return 1
    fi
  done
  return 0
}

# Try each method
SUCCESS=0

if command -v markdown-pdf &> /dev/null; then
  if convert_with_markdown_pdf; then
    SUCCESS=1
  fi
fi

if [ $SUCCESS -eq 0 ] && command -v pandoc &> /dev/null; then
  if convert_with_pandoc; then
    SUCCESS=1
  fi
fi

if [ $SUCCESS -eq 0 ] && command -v weasyprint &> /dev/null; then
  if convert_with_weasyprint; then
    SUCCESS=1
  fi
fi

if [ $SUCCESS -eq 0 ]; then
  echo ""
  echo "❌ No PDF conversion tools found!"
  echo ""
  echo "Please install one of:"
  echo "  1. markdown-pdf: npm install -g markdown-pdf"
  echo "  2. pandoc: apt-get install pandoc texlive-xetex"
  echo "  3. weasyprint: pip install weasyprint"
  echo ""
  exit 1
fi

echo ""
echo "=================================================="
echo "✅ PDF Generation Complete!"
echo "=================================================="
echo ""
echo "Generated PDF files:"
ls -lh docs/pdf/*.pdf
echo ""
echo "To add PDFs to git:"
echo "  git add docs/pdf/*.pdf"
echo "  git commit -m \"Add PDF documentation\""
echo "  git push"
echo ""
echo "Or keep PDFs excluded (recommended):"
echo "  Add 'docs/pdf/' to .gitignore"
echo "  Generate PDFs on demand with this script"
echo ""
echo "=================================================="
