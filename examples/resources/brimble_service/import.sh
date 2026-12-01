terraform import brimble_service.web web

# When services in different environments share a name
terraform import brimble_service.web staging/web
