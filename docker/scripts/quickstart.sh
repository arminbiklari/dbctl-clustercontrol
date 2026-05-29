#!/bin/bash

# dbctl Quick Start Script
# This script helps you quickly set up and run dbctl

set -e

# Colors for output
RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
BLUE='\033[0;34m'
NC='\033[0m' # No Color

# Functions
print_header() {
    echo -e "${BLUE}========================================${NC}"
    echo -e "${BLUE}$1${NC}"
    echo -e "${BLUE}========================================${NC}"
}

print_success() {
    echo -e "${GREEN}✓ $1${NC}"
}

print_error() {
    echo -e "${RED}✗ $1${NC}"
}

print_warning() {
    echo -e "${YELLOW}⚠ $1${NC}"
}

print_info() {
    echo -e "${BLUE}ℹ $1${NC}"
}

# Check prerequisites
check_prerequisites() {
    print_header "Checking Prerequisites"

    if ! command -v docker &> /dev/null; then
        print_error "Docker is not installed. Please install Docker first."
        exit 1
    fi
    print_success "Docker is installed"

    if ! command -v docker-compose &> /dev/null; then
        print_error "Docker Compose is not installed. Please install Docker Compose first."
        exit 1
    fi
    print_success "Docker Compose is installed"

    # Check Docker daemon
    if ! docker info &> /dev/null; then
        print_error "Docker daemon is not running. Please start Docker."
        exit 1
    fi
    print_success "Docker daemon is running"
}

# Setup environment
setup_env() {
    print_header "Setting Up Environment"

    if [ ! -f .env ]; then
        print_info "Creating .env file from .env.example..."
        if [ -f .env.example ]; then
            cp .env.example .env
            print_success ".env file created"
        else
            print_error ".env.example not found"
            exit 1
        fi
    else
        print_warning ".env file already exists, skipping"
    fi

    # Check if credentials are set
    if grep -q "change_me" .env; then
        print_warning "Default credentials detected in .env"
        read -p "Do you want to edit .env now? (y/n) " -n 1 -r
        echo
        if [[ $REPLY =~ ^[Yy]$ ]]; then
            ${EDITOR:-nano} .env
        fi
    fi
}

# Create directories
create_directories() {
    print_header "Creating Directories"

    mkdir -p data/mysql
    mkdir -p docker/nginx/ssl
    mkdir -p logs

    print_success "Directories created"
}

# Build images
build_images() {
    print_header "Building Docker Images"

    print_info "This may take several minutes..."
    if docker-compose build; then
        print_success "Docker images built successfully"
    else
        print_error "Failed to build Docker images"
        exit 1
    fi
}

# Start services
start_services() {
    print_header "Starting Services"

    print_info "Starting containers..."
    if docker-compose up -d; then
        print_success "Services started"
    else
        print_error "Failed to start services"
        exit 1
    fi

    # Wait for services to be healthy
    print_info "Waiting for services to be healthy..."
    sleep 5

    max_attempts=30
    attempt=0

    while [ $attempt -lt $max_attempts ]; do
        if docker-compose ps | grep -q "healthy"; then
            print_success "All services are healthy"
            return 0
        fi
        attempt=$((attempt + 1))
        echo "  Attempt $attempt/$max_attempts..."
        sleep 2
    done

    print_warning "Services are taking longer than expected. This is normal for first startup."
}

# Display information
display_info() {
    print_header "dbctl is Ready!"

    echo ""
    echo "Access the application:"
    echo "  Web UI:        http://localhost"
    echo "  API:           http://localhost:8081/api/v1"
    echo ""
    echo "Container status:"
    docker-compose ps
    echo ""
    echo "View logs:"
    echo "  docker-compose logs -f"
    echo "  docker-compose logs -f dbctld"
    echo "  docker-compose logs -f nginx"
    echo ""
    echo "Useful commands:"
    echo "  make health          - Check service health"
    echo "  make logs            - View logs"
    echo "  make shell-api       - Shell into API container"
    echo "  make shell-mysql     - Shell into MySQL container"
    echo "  make test            - Run tests"
    echo "  make down            - Stop services"
    echo ""
    echo "For more commands, run: make help"
    echo ""
    print_success "Setup complete!"
}

# Cleanup on exit
cleanup() {
    # Nothing to clean up for now
    true
}

trap cleanup EXIT

# Main script
main() {
    print_header "dbctl Quick Start"
    echo ""

    # Change to script directory
    SCRIPT_DIR="$( cd "$( dirname "${BASH_SOURCE[0]}" )" && pwd )"
    PROJECT_ROOT="$(cd "$SCRIPT_DIR/../.." && pwd)"
    cd "$PROJECT_ROOT"

    # Run setup steps
    check_prerequisites
    setup_env
    create_directories

    # Ask to build
    read -p "Build Docker images? (y/n) " -n 1 -r
    echo
    if [[ $REPLY =~ ^[Yy]$ ]]; then
        build_images
    fi

    # Start services
    read -p "Start services? (y/n) " -n 1 -r
    echo
    if [[ $REPLY =~ ^[Yy]$ ]]; then
        start_services
        display_info
    else
        print_info "To start services manually, run: docker-compose up -d"
    fi
}

# Run main function
main "$@"
