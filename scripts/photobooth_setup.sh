#!/bin/bash
# photobooth_setup.sh - Sets up critical environment variables for the Photobooth application.
#
# IMPORTANT: Replace placeholder values with actual, secure secrets.
# This script must be run in the root of the project before starting any service.

echo "--- Photobooth Environment Setup ---"

# 1. JWT Secret Key (Security Fix)
export JWT_SECRET="YOUR_REAL_SECURE_JWT_SECRET_KEY_HERE"
echo "Set JWT_SECRET. ***REMINDER: CHANGE THIS VALUE!***"

# 2. File Storage Base Path (Security/Architecture)
export PHOTOBOOTH_BASE_PATH="$(pwd)/data/photos"
mkdir -p "$PHOTOBOOTH_BASE_PATH"
echo "Set PHOTOBOOTH_BASE_PATH: $PHOTOBOOTH_BASE_PATH"

# 3. Database connection string (Required for API to run)
export DATABASE_URL="postgresql://user:password@localhost:5432/photobooth_db?sslmode=disable"
echo "Set DATABASE_URL (Placeholder)."

echo "--- Setup Complete ---"
echo "Please ensure all secrets are real and update the placeholders above."