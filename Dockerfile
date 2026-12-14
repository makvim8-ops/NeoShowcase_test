FROM nginx:stable-alpine

# トップページとして簡単な HTML を配置する
RUN printf '%s\n' \
    '<!DOCTYPE html>' \
    '<html lang="ja">' \
    '<head><meta charset="utf-8"><title>NeoShowcase test</title></head>' \
    '<body><h1>NeoShowcase test</h1><p>Hello from NeoShowcase!</p></body>' \
    '</html>' \
    > /usr/share/nginx/html/index.html

EXPOSE 80
