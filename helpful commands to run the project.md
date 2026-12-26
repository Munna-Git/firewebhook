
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



