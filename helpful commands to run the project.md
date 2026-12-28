
#This is to enable Go and make .exe to start the project in bash

## 1. Remove old PATH lines I had you add, so they don't pile up
sed -i '/Program Files\/Go\/bin/d; /Docker\/resources\/bin/d; /Strawberry\/perl\/bin/d' ~/.bashrc

## 2. Add a clean block that also strips the broken entry
cat >> ~/.bashrc <<'EOF'
PATH="${PATH//'C:\Program Files\Gin;'/}"
export PATH="/c/Program Files/Go/bin:/c/Program Files/Docker/Docker/resources/bin:/d/Strawberry/perl/bin:$PATH"
EOF

## 3. Reload
source ~/.bashrc    





# Non-Perl version
#This is to enable Go and make .exe to start the project in bash

## 1. Remove old PATH lines I had you add, so they don't pile up
sed -i '/Program Files\/Go\/bin/d; /Docker\/resources\/bin/d' ~/.bashrc

## 2. Add a clean block that also strips the broken entry
cat >> ~/.bashrc <<'EOF'
PATH="${PATH//'C:\Program Files\Gin;'/}"
export PATH="/c/Program Files/Go/bin:/c/Program Files/Docker/Docker/resources/bin:$PATH"
EOF

## 3. Reload
source ~/.bashrc



# Includes all the tools paths
## 1. Remove old PATH lines I had you add, so they don't pile up
sed -i '/Program Files\/Go\/bin/d; /Docker\/resources\/bin/d; /Strawberry\/perl\/bin/d' ~/.bashrc

## 2. Add a clean block that also strips the broken entry
cat >> ~/.bashrc <<'EOF'
PATH="${PATH//'C:\Program Files\Gin;'/}"
export PATH="/d/nodejs:/c/Program Files/Go/bin:/c/Program Files/Docker/Docker/resources/bin:/d/Strawberry/perl/bin:$PATH"
EOF

## 3. Reload
source ~/.bashrc





# For addding the batch changes to main
Remove-Item "$env:TEMP\fw-batch" -Recurse -Force -ErrorAction SilentlyContinue

Expand-Archive "$HOME\Downloads\firewebhook-batch3.zip" -DestinationPath "$env:TEMP\fw-batch" -Force

Copy-Item "$env:TEMP\fw-batch\firewebhook\*" -Destination "." -Recurse -Force



Remove-Item -Recurse -Force "$env:TEMP\fw-batch" -ErrorAction SilentlyContinue
Expand-Archive -Force "$HOME\Downloads\firewebhook-batch6.zip" "$env:TEMP\fw-batch"
Copy-Item -Recurse -Force "$env:TEMP\fw-batch\firewebhook\*" .