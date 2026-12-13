# Git Push Instructions for Cozen Project

This document provides step-by-step instructions to push the Cozen project to GitHub.

---

## Option 1: Create New Repository (Recommended)

### Step 1: Initialize Git Repository

```bash
cd /home/morris/cozen

# Initialize git
git init

# Add all files
git add .

# Create first commit
git commit -m "Initial commit: Complete Cozen Harness (Phases 1-8)"
```

### Step 2: Create GitHub Repository

1. Go to https://github.com/new
2. Enter repository name: **cozen**
3. Description: Agent Harness for Penetration Testing
4. Public or Private: Choose as needed
5. Click "Create repository"

### Step 3: Add Remote and Push

```bash
# Add remote (replace YOUR_USERNAME with your GitHub username)
git remote add origin git@github.com:YOUR_USERNAME/cozen.git

# Push to GitHub
git push -u origin main
```

---

## Option 2: Push to Existing Repository

If you already have a GitHub repository:

```bash
cd /home/morris/cozen

# Initialize git
git init

# Add all files
git add .

# Create first commit
git commit -m "Initial commit: Complete Cozen Harness (Phases 1-8)"

# Add your existing repository as remote
git remote add origin git@github.com:YOUR_USERNAME/cozen.git

# Push to GitHub
git push -u origin main
```

---

## Option 3: If You Already Have a Local Git Repo

If you already initialized git but haven't committed:

```bash
cd /home/morris/cozen

# Add all files
git add .

# Create commit
git commit -m "Initial commit: Complete Cozen Harness (Phases 1-8)"

# Add remote and push
git remote add origin git@github.com:YOUR_USERNAME/cozen.git
git push -u origin main
```

---

## Complete GitHub Setup

After pushing, you should also:

1. **Create a README**: The project already has a comprehensive `README.md`
2. **Add .gitignore**: Already included
3. **Set up branch protection** (recommended for main branch)
4. **Add issues and project board** (optional)
5. **Set up GitHub Actions** for CI/CD (optional)

---

## Recommended .gitignore for Go Projects

The project already includes a `.gitignore` file with:
- Go build artifacts (bin/, pkg/, *.exe, *.so, *.a)
- Dependency directories (vendor/)
- IDE files (.idea/, .vscode/)
- OS files (.DS_Store, Thumbs.db)
- Logs (*.log)
- Test output (coverage.*)
- Docker files (Dockerfile, docker-compose.*.yml)
- Environment files (.env, *.local)

---

## Commit Message Guidelines

For future commits, please use:

```bash
# Feature
 git commit -m "feat: add new security tool plugin"

# Fix
git commit -m "fix: resolve authentication middleware bug"

# Documentation
git commit -m "docs: update deployment guide"

# Chore
git commit -m "chore: update dependencies"
```

---

## Project Structure on GitHub

After pushing, your repository will have:

```
cozen/
├── .gitignore
├── .dockerignore
├── Dockerfile
├── Makefile
├── README.md
├── SETUP.md
├── DEPLOYMENT.md
├── BUILD_NOTES.md
├── COMPLETE_SUMMARY.md
├── AUTHENTICATION_SUMMARY.md
├── PLUGIN_SYSTEM_SUMMARY.md
├── config.yaml
├── version.txt
├── go.mod
├── go.sum
├── cmd/
│   └── cozen/
│       └── main.go
├── internal/
│   ├── agent/
│   ├── api/
│   ├── db/
│   ├── plugin/
│   └── proxy/
├── web/
│   └── console/
│       └── (Next.js files)
├── k8s/
│   └── (Kubernetes manifests)
└── docker-compose*.yml
```

---

## Tagging the Release

After pushing, create a release tag:

```bash
# Create version 0.1.0 tag
git tag v0.1.0

# Push tag to GitHub
git push origin v0.1.0

# Create GitHub release (via web interface)
# Go to: https://github.com/YOUR_USERNAME/cozen/releases/new
# Select tag v0.1.0
# Add release notes from COMPLETE_SUMMARY.md
```

---

## Troubleshooting

### Error: Repository not found
```
Solution: Make sure you created the repository on GitHub first
```

### Error: Permission denied (publickey)
```
Solution: Set up SSH keys or use HTTPS
```

### Error: Updates were rejected
```
Solution: Force push (only for initial commit)
git push -u origin main --force
```

### Error: No tracked branch
```
Solution: Use -u flag to set upstream
git push -u origin main
```

---

## Next Steps After Pushing

1. **Verify on GitHub**: Check that all files are present
2. **Set up CI/CD**: Add GitHub Actions workflow (`.github/workflows/`)
3. **Add contributors**: Set up CONTRIBUTING.md
4. **Create issues**: Track bugs and feature requests
5. **Set up discussions**: For community questions
6. **Add license**: Already included (MIT)

---

## GitHub Actions Example

Create `.github/workflows/go.yml`:

```yaml
name: Go

on:
  push:
    branches: [ main ]
  pull_request:
    branches: [ main ]

jobs:
  build:
    runs-on: ubuntu-latest
    steps:
    - uses: actions/checkout@v4

    - name: Set up Go
      uses: actions/setup-go@v4
      with:
        go-version: 1.21

    - name: Download dependencies
      run: go mod download

    - name: Build
      run: go build -v ./...

    - name: Test
      run: go test -v ./...
```

---

## Summary

The Cozen project is complete and ready to be pushed to GitHub. 
Use the instructions above to initialize git, create a repository, and push all code.

After pushing, the project will be available at:
**https://github.com/YOUR_USERNAME/cozen**

---

## Need Help?

If you encounter any issues:
1. Check that you have git installed: `git --version`
2. Check that you have GitHub CLI or SSH keys set up
3. Verify the repository exists on GitHub
4. Make sure you have permission to push to the repository

---

**The Cozen project is ready to be shared with the world!** 🎉
