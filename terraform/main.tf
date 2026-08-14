# ==========================================================================================================================================
# Kubernetes Private Secret Sandbox
# ==========================================================================================================================================
resource "kubernetes_secret" "explore_api_secret" {
    metadata {
        name      = "explore-api-secret"
        namespace = "default"
    }

    type = "Opaque"

    data = {
        # Placeholders retained for future TLS mesh certificates mapping parameters
    }
}

# ==========================================================================================================================================
# Kubernetes Deployment Framework (Reconfigured for Cache Only Microservice Execution)
# ==========================================================================================================================================
resource "kubernetes_deployment" "explore_api" {
    metadata {
        name      = "explore-api-deployment"
        namespace = "default"
        labels = {
            app = "exploreAPI"
        }
    }

    spec {
        replicas = 2 # 🚀 

        strategy {
            type = "RollingUpdate"
            rolling_update {
                max_surge       = "1"
                max_unavailable = "0"
            }
        }

        selector {
            match_labels = {
                app = "exploreAPI"
            }
        }

        template {
            metadata {
                labels = {
                    app = "exploreAPI"
                }
            }

            spec {
                container {
                    name              = "exploreAPI"
                    image             = "${var.aws_account_id}.dkr.ecr.${var.aws_region}://{var.repository_name}:${var.image_tag}"
                    image_pull_policy = "IfNotPresent"

                    port {
                        container_port = 8080
                        name           = "http"
                    }

                    security_context {
                        run_as_non_root = true
                        run_as_user     = 10001
                    }

                    env {
                        name  = "PORT"
                        value = "8080"
                    }

                    env {
                        name  = "Explore_SERVICE_ADDR"
                        value = "explore-service.default.svc.cluster.local:50051"
                    }

                    env {
                        name  = "CACHE_SERVICE_ADDR"
                        value = "explore-service-cache.default.svc.cluster.local:50052"
                    }

                    resources {
                        limits = {
                            cpu    = "500m"
                            memory = "512Mi"
                        }
                        requests = {
                            cpu    = "100m"
                            memory = "256Mi"
                        }
                    }
                }
            }
        }
    }
}

# ==========================================================================================================================================
# Kubernetes Service Layer
# ==========================================================================================================================================
resource "kubernetes_service" "explore_api" {
    metadata {
        name      = "explore-api-service"
        namespace = "default"
    }

    spec {
        selector = {
            app = "exploreAPI"
        }

        port {
            protocol    = "TCP"
            port        = 8080
            target_port = 8080

            # NodePort (The Direct-to-Machine Way) method
            # node_port   = 30125 # Outside client connect to NodeIP
        }

        type = "ClusterIP" # 💡 Using ClusterIP for internal communication within the Kubernetes cluster

        # NodePort (The Direct-to-Machine Way) method
        # type = "NodePort" # 💡 Using NodePort for external access to the service through a specific port on each node
        # Ensures traffic hits pods on the landing node directly, reducing network jitter
        # external_traffic_policy = "Local" 
    }
}

# 💡 Ingress Resource for REST API (HTTP/1.1) Traffic Routing with load balancer
resource "kubernetes_ingress" "explore_api" {
    metadata {
        name      = "explore-api-ingress"
        namespace = "default"
        annotations = {
            # FORCES the backend proxy connection to use pure API (HTTP/1.1)
            "nginx.ingress.kubernetes.io/backend-protocol" = "HTTP"

            # Forces SSL/TLS redirection for public API traffic endpoints
            "nginx.ingress.kubernetes.io/ssl-redirect" = "true"

            # FAIL-FAST PATTERN: Drops idle zombie TCP connections after 30s instead of keeping 24hr streams
            "nginx.ingress.kubernetes.io/proxy-read-time" = "60"
            "nginx.ingress.kubernetes.io/proxy-send-time" = "60"

            # BUFFERING OPTIMIZATION: Allows NGINX to buffer large JSON responses, freeing pod memory allocation
            "nginx.ingress.kubernetes.io/proxy-buffering" = "on"
        }
    }

    spec {
        ingress_class_name = "nginx"

        # Enforces TLS termination-mandatory for production API (HTTP/1.1)
        tls {
            hosts       = ["api.example.com"]
            secret_name = kubernetes_secret.explore_api_secret.metadata[0].name 
        }

        rule {
            host = "api.example.com"

            # Note: K8s schema naming dictates the use of the "http" block here,
            # but the annotations above redefine the entire server block to run on pure grpc.
            http {
                path {
                    path      = "/"
                    path_type = "Prefix"

                    backend {
                        service {
                            name = kubernetes_service.explore_api.metadata[0].name
                            port {
                                number = 8080 # API Port
                            }
                        }
                    }
                }
            }
        }
    }
}