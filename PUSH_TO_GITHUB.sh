#!/bin/bash

# Cozen - Push to GitHub Script
# This script will help you push the Cozen project to GitHub

echo "=================================================="
echo "   Cozen - Push to GitHub"
echo "=================================================="
echo ""

# Check if git is installed
if ! command -v git &> /dev/null; then
    echo "❌ Error: git is not installed"
    echo "Please install git first: https://git-scm.com/downloads"
    exit 1
fi

# Check if we're in the cozen directory
if [ ! -f "README.md" ]; then
    echo "❌ Error: Not in Cozen directory"
    echo "Please cd to /home/morris/cozen first"
    exit 1
fi

# Check if git is initialized
if [ ! -d ".git" ]; then
    echo "⚠️  Git not initialized. Initializing..."
    git init
    git add .
    git commit -m "Initial commit: Complete Cozen Harness (Phases 1-8)"
    echo "✅ Git initialized"
fi

echo ""
echo "Enter your GitHub username (e.g., morrisraybrooks):"
read GITHUB_USERNAME

if [ -z "$GITHUB_USERNAME" ]; then
    echo "❌ Error: Username cannot be empty"
    exit 1
fi

# Check if repository exists
REPO_URL="https://github.com/$GITHUB_USERNAME/cozen.git"

echo ""
echo "Checking if repository exists at:"
echo "  $REPO_URL"
echo ""

# Try to check if repo exists
if curl -s -I "https://github.com/$GITHUB_USERNAME/cozen" | grep -q "200 OK"; then
    echo "✅ Repository exists!"
else
    echo "❌ Repository does not exist."
    echo ""
    echo "Would you like to create it?"
    echo "1) Yes, create on GitHub (opens browser)"
    echo "2) No, use existing repository"
    echo "3) Exit"
    echo ""
    read -p "Enter choice [1-3]: " choice
    
    case $choice in
        1)
            echo ""
            echo "Creating repository on GitHub..."
            echo "Opening browser to: https://github.com/new"
            xdg-open "https://github.com/new?name=cozen&description=Agent+Harness+for+Penetration+Testing" || echo "Please manually visit: https://github.com/new"
            echo ""
            echo "After creating the repository, run this script again."
            exit 0
            ;;
        2)
            echo ""
            echo "Please enter the full repository URL:"
            read REPO_URL
            ;;
        3)
            exit 0
            ;;
        *)
            echo "Invalid choice"
            exit 1
            ;;
    esac
fi

echo ""
echo "Adding remote and pushing..."
echo ""

# Add remote
git remote add origin "$REPO_URL"

# Push to GitHub
echo "Pushing to GitHub..."
if git push -u origin main; then
    echo ""
    echo "=================================================="
    echo "✅ SUCCESS!"
    echo "=================================================="
    echo ""
    echo "Repository pushed to:"
    echo "  $REPO_URL"
    echo ""
    echo "You can now access your repository at:"
    echo "  https://github.com/$GITHUB_USERNAME/cozen"
    echo ""
    echo "Next steps:"
    echo "  1. Create a new release (v0.1.0)"
    echo "  2. Set up GitHub Actions for CI/CD"
    echo "  3. Add CONTRIBUTING.md"
    echo "  4. Set up branch protection"
    echo ""
else
    echo ""
    echo "❌ Failed to push to GitHub"
    echo ""
    echo "This might be because:"
    echo "  1. SSH keys are not set up"
    echo "  2. You don't have permission to push"
    echo "  3. The repository doesn't exist"
    echo ""
    echo "Solution:"
    echo "  1. Set up SSH keys: https://docs.github.com/en/authentication/connecting-to-github-with-ssh"
    echo "  2. Or use HTTPS: git remote set-url origin https://github.com/$GITHUB_USERNAME/cozen.git"
    echo "  3. Then try: git push -u origin main"
    echo ""
    exit 1
fi

echo "=================================================="
