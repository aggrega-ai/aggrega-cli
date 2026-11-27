variable "ports" {
  type = list(number)
}

resource "aws_security_group" "web" {
  count      = 1
  provider   = aws.west
  depends_on = [aws_vpc.main]
  name       = "web-${count.index}"

  ingress {
    from_port   = 443
    to_port     = 443
    cidr_blocks = ["10.0.0.0/8", "172.16.0.0/12"]
  }

  ingress {
    from_port   = 80
    to_port     = 80
    cidr_blocks = ["10.0.0.0/8"]
  }

  egress {
    from_port = 0
    to_port   = 0
    protocol  = "-1"

    dynamic "nested" {
      for_each = var.ports
      content {
        port = nested.value
      }
    }
  }

  timeouts {}

  tags = {
    Name = "web"
  }

  dynamic "ingress" {
    for_each = var.ports
    content {
      from_port = ingress.value
      to_port   = ingress.value
    }
  }

  lifecycle {
    create_before_destroy = true
  }
}

resource "aws_security_group" "each" {
  for_each = toset(["a"])
  name     = "each"
}
