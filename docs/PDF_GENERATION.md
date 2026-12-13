# PDF Documentation Generation

This guide explains how to generate PDF versions of all Cozen documentation.

---

## Method 1: Using markdown-pdf (Recommended)

### Step 1: Install markdown-pdf

```bash
npm install -g markdown-pdf
```

### Step 2: Run the Conversion Script

```bash
# Navigate to the project directory
cd /home/morris/cozen

# Run the conversion script
node scripts/generate-pdfs.js
```

This will:
- Create a `docs/pdf/` directory
- Convert all markdown files to PDF
- Output status for each file
- Update .gitignore to exclude PDFs (optional)

### Step 3: Add PDFs to Git (Optional)

If you want to track PDFs in your repository:

```bash
# Add all PDFs
git add docs/pdf/*.pdf

# Commit
git commit -m "Add PDF documentation"

# Push
git push
```

---

## Method 2: Using Pandoc

### Step 1: Install Pandoc

```bash
# Ubuntu/Debian
apt-get install pandoc texlive-xetex

# MacOS
brew install pandoc

# Windows (Chocolatey)
choco install pandoc
```

### Step 2: Convert Individual Files

```bash
# Convert a single file
pandoc README.md -o docs/pdf/README.pdf

# Convert all files
for file in *.md k8s/*.md; do
  pandoc "$file" -o "docs/pdf/${file%.md}.pdf"
done
```

### Step 3: Batch Conversion Script

Create `scripts/generate-pdfs-pandoc.sh`:

```bash
#!/bin/bash

# Create PDF directory
mkdir -p docs/pdf

# List of markdown files
files=(
  README.md
  SETUP.md
  DEPLOYMENT.md
  BUILD_NOTES.md
  COMPLETE_SUMMARY.md
  AUTHENTICATION_SUMMARY.md
  PLUGIN_SYSTEM_SUMMARY.md
  k8s/README.md
)

# Convert each file
for file in "${files[@]}"; do
  if [ -f "$file" ]; then
    echo "Converting: $file"
    pandoc "$file" -o "docs/pdf/${file%.md}.pdf" --pdf-engine=xelatex
  fi
done

echo "All PDFs generated in docs/pdf/"
```

Make it executable:
```bash
chmod +x scripts/generate-pdfs-pandoc.sh
./scripts/generate-pdfs-pandoc.sh
```

---

## Method 3: Using WeasyPrint

### Step 1: Install WeasyPrint

```bash
pip install weasyprint
```

### Step 2: Convert Files

```bash
# Convert a single file
weasyprint README.md docs/pdf/README.pdf

# Convert all files
for file in *.md; do
  weasyprint "$file" "docs/pdf/${file%.md}.pdf"
done
```

---

## Method 4: Using Online Converters

If you don't want to install anything locally, you can use online converters:

1. **Dillinger**: https://dillinger.io/
   - Open file
   - Export as PDF

2. **Markdown to PDF**: https://www.markdowntopdf.com/
   - Upload or paste markdown
   - Download PDF

3. **Pandoc Online**: https://pandoc.org/try/
   - Paste markdown
   - Select PDF output
   - Download

---

## List of Files to Convert

The following markdown files should be converted to PDF:

### Root Directory
- README.md
- SETUP.md
- DEPLOYMENT.md
- BUILD_NOTES.md
- COMPLETE_SUMMARY.md
- AUTHENTICATION_SUMMARY.md
- PLUGIN_SYSTEM_SUMMARY.md
- GIT_PUSH_INSTRUCTIONS.md
- PUSH_NOW.md
- version.txt (optional)

### k8s Directory
- k8s/README.md

### Internal Documentation
- docs/PDF_GENERATION.md (this file)

---

## Expected Output

After conversion, the `docs/pdf/` directory will contain:

```
docs/pdf/
├── README.pdf
├── SETUP.pdf
├── DEPLOYMENT.pdf
├── BUILD_NOTES.pdf
├── COMPLETE_SUMMARY.pdf
├── AUTHENTICATION_SUMMARY.pdf
├── PLUGIN_SYSTEM_SUMMARY.pdf
├── GIT_PUSH_INSTRUCTIONS.pdf
├── PUSH_NOW.pdf
└── k8s_README.pdf
```

---

## Tips for Better PDFs

1. **Custom CSS**: Create a custom CSS file for consistent styling
   ```bash
   pandoc README.md -o README.pdf --css=styles.css
   ```

2. **Table of Contents**: Add a table of contents
   ```bash
   pandoc README.md -o README.pdf --toc
   ```

3. **Metadata**: Add metadata like title and author
   ```bash
   pandoc README.md -o README.pdf \
     --metadata title="Cozen Documentation" \
     --metadata author="Cozen Team"
   ```

4. **Page Size**: Use A4 or Letter
   ```bash
   pandoc README.md -o README.pdf --variable papersize=a4
   ```

5. **Margins**: Adjust margins
   ```bash
   pandoc README.md -o README.pdf \
     --variable geometry:margin=1in
   ```

---

## Batch Conversion Script (Universal)

Create `scripts/generate-all-pdfs.sh`:

```bash
#!/bin/bash

# Universal PDF generation script
# Tries multiple methods until one works

set -e

# Create output directory
mkdir -p docs/pdf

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

# Try method 1: markdown-pdf
if command -v markdown-pdf &> /dev/null; then
  echo "Using markdown-pdf..."
  for file in "${FILES[@]}"; do
    if [ -f "$file" ]; then
      echo "  Converting: $file"
      markdown-pdf "$file" -o "docs/pdf/${file%.md}.pdf"
    fi
  done
  exit 0
fi

# Try method 2: pandoc
if command -v pandoc &> /dev/null; then
  echo "Using pandoc..."
  for file in "${FILES[@]}"; do
    if [ -f "$file" ]; then
      echo "  Converting: $file"
      pandoc "$file" -o "docs/pdf/${file%.md}.pdf" --pdf-engine=xelatex
    fi
  done
  exit 0
fi

# Try method 3: weasyprint
if command -v weasyprint &> /dev/null; then
  echo "Using weasyprint..."
  for file in "${FILES[@]}"; do
    if [ -f "$file" ]; then
      echo "  Converting: $file"
      weasyprint "$file" "docs/pdf/${file%.md}.pdf"
    fi
  done
  exit 0
fi

# No tools found
 echo "Error: No PDF conversion tools found!"
 echo "Please install one of:"
 echo "  - markdown-pdf: npm install -g markdown-pdf"
 echo "  - pandoc: apt-get install pandoc texlive-xetex"
 echo "  - weasyprint: pip install weasyprint"
 exit 1
```

Make it executable:
```bash
chmod +x scripts/generate-all-pdfs.sh
./scripts/generate-all-pdfs.sh
```

---

## Verifying PDFs

After conversion, verify the PDFs:

```bash
# List all PDFs
ls -lh docs/pdf/

# Check PDF info
for pdf in docs/pdf/*.pdf; do
  echo "$pdf:"
  pdfinfo "$pdf" | grep -E "Pages|Title|Author"
  echo ""
done
```

---

## Adding PDFs to Git

If you want to track PDFs in your repository:

```bash
# Add all PDFs
git add docs/pdf/*.pdf

# Commit
git commit -m "Add PDF documentation"

# Push
git push
```

If you don't want to track PDFs (recommended):
- Add `docs/pdf/` to `.gitignore`
- Generate PDFs on demand using the scripts

---

## Recommended: Use Git LFS for PDFs

If you decide to track PDFs, consider using Git LFS:

```bash
# Install Git LFS
git lfs install

# Track PDF files
git lfs track "docs/pdf/*.pdf"

# Add to git
git add .gitattributes
git add docs/pdf/*.pdf

# Commit and push
git commit -m "Add PDF documentation with LFS"
git push
```

---

## Cleanup

To remove all generated PDFs:

```bash
rm -rf docs/pdf/*
```

---

## Summary

| Method | Tool | Command |
|--------|------|---------|
| Recommended | markdown-pdf | `npm install -g markdown-pdf` then `node scripts/generate-pdfs.js` |
| Reliable | pandoc | `pandoc file.md -o file.pdf` |
| Simple | weasyprint | `weasyprint file.md file.pdf` |
| No Install | Online converters | Use browser |

Choose the method that works best for your environment!
