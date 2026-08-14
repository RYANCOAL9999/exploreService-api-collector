package main

import (
	"context"
	cachePB "exploreService-api-collector/pb/cache"
	explorePB "exploreService-api-collector/pb/explore"
	"fmt"
	"log"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

type GatewayServer struct {
	exploreClient explorePB.ExploreServiceClient
	cacheClient   cachePB.CacheServiceClient
}

func (s *GatewayServer) PutDecisionHandler(c *gin.Context) {
	var req struct {
		ActorUserID     string `json:"actor_user_id" binding:"required"`
		RecipientUserID string `json:"recipient_user_id" binding:"required"`
		LikedRecipient  bool   `json:"liked_recipient"`
	}

	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid payload parameters"})
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	// Con job
	// after do the migration on the databases.
	// May be 2:00 am to 5:00 am
	// Using AWS Kafka
	// _, err := s.exploreClient.PutDecision(ctx, &explorePB.DecisionRequest{
	// 	ActorUserId:     req.ActorUserID,
	// 	RecipientUserId: req.RecipientUserID,
	// 	LikedRecipient:  req.LikedRecipient,
	// })
	// if err != nil {
	// 	c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to save decision persistence: " + err.Error()})
	// 	return
	// }

	_, _ = s.cacheClient.AppendNewLikeToCache(ctx, &cachePB.AppendRequest{
		ActorUserId:     req.ActorUserID,
		RecipientUserId: req.RecipientUserID,
		LikedRecipient:  req.LikedRecipient,
	})

	if req.LikedRecipient {
		matchResp, err := s.exploreClient.MutualLikes(ctx, &explorePB.DecisionRequest{
			ActorUserId:     req.ActorUserID,
			RecipientUserId: req.RecipientUserID,
			LikedRecipient:  true,
		})

		if err == nil && matchResp.GetMutualLikes() {
			log.Printf("[Match!] %s 與 %s is matched! After Delete it", req.ActorUserID, req.RecipientUserID)

			_, _ = s.cacheClient.RemoveMutualMatchFromCache(ctx, &cachePB.EvictRequest{
				UserA: req.ActorUserID,
				UserB: req.RecipientUserID,
			})

			c.JSON(http.StatusOK, gin.H{"status": "success", "mutual_match": true})
			return
		}
	}

	c.JSON(http.StatusOK, gin.H{"status": "success", "mutual_match": false})
}

func (s *GatewayServer) GetLikedYouCountHandler(c *gin.Context) {
	recipientID := c.Query("recipient_user_id")
	if recipientID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "recipient_user_id is required"})
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	cacheResp, err := s.cacheClient.GetLikedYouCount(ctx, &cachePB.CountRequest{
		RecipientUserId: recipientID,
	})
	if err == nil {
		c.JSON(http.StatusOK, gin.H{"count": cacheResp.GetCount(), "source": "cache"})
		return
	}

	dbResp, err := s.exploreClient.CountLikedYou(ctx, &explorePB.CountLikedYouRequest{
		RecipientUserId: recipientID,
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Database fallback counter failed: " + err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{"count": dbResp.GetCount(), "source": "database"})
}

func (s *GatewayServer) ListNewLikedYouHandler(c *gin.Context) {
	recipientID := c.Query("recipient_user_id")
	token := c.Query("pagination_token")
	sizeStr := c.Query("page_size")

	if recipientID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "recipient_user_id is required"})
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()

	var pageSize int = 10
	if sizeStr != "" {
		if _, err := fmt.Sscanf(sizeStr, "%d", &pageSize); err != nil || pageSize <= 0 {
			pageSize = 10
		}
	}

	rep, err := s.cacheClient.ListNewLikedYouFromCache(ctx, &cachePB.CacheListRequest{
		RecipientUserId: recipientID,
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to list new likers from Redis: " + err.Error()})
		return
	}

	var pbLikers []*explorePB.ListLikedYouResponse_Liker
	for _, l := range rep.GetLikers() {
		pbLikers = append(pbLikers, &explorePB.ListLikedYouResponse_Liker{
			ActorId:       l.GetActorId(),
			UnixTimestamp: l.GetUnixTimestamp(),
		})
	}

	startIndex := 0

	if token != "" {
		found := false
		for i, l := range pbLikers {
			if l.GetActorId() == token {
				startIndex = i + 1
				found = true
				break
			}
		}

		if !found || startIndex >= len(pbLikers) {
			c.JSON(http.StatusOK, &explorePB.ListLikedYouResponse{
				Likers:              []*explorePB.ListLikedYouResponse_Liker{},
				NextPaginationToken: nil,
			})
			return
		}
	}

	remainingLikers := pbLikers[startIndex:]
	totalRemaining := len(remainingLikers)

	var finalPBList []*explorePB.ListLikedYouResponse_Liker
	var nextToken *string

	if totalRemaining <= pageSize {
		finalPBList = remainingLikers
		nextToken = nil
	} else {
		finalPBList = remainingLikers[:pageSize]
		nextTokenStr := finalPBList[pageSize-1].GetActorId()
		nextToken = &nextTokenStr
	}

	c.JSON(http.StatusOK, &explorePB.ListLikedYouResponse{
		Likers:              finalPBList,
		NextPaginationToken: nextToken,
	})

	// The next day the New List data will be a old data.
	// Need to get it for redis and delete it, after do the migration on the databases.
	// Use Crop job to do it. 15 millions user is too big for read too much with ListLikedYouHandler
	// So it is big hardware issues.
	// Future, It need to make a batching job with golang to run a Crop job on machine.
}

func (s *GatewayServer) ListLikedYouHandler(c *gin.Context) {
	recipientID := c.Query("recipient_user_id")
	token := c.Query("pagination_token")
	sizeStr := c.Query("page_size")

	if recipientID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "recipient_user_id is required"})
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()

	req := &explorePB.ListLikedYouRequest{RecipientUserId: recipientID}
	if token != "" {
		req.PaginationToken = &token
	}
	if sizeStr != "" {
		var size uint32
		if _, err := fmt.Sscanf(sizeStr, "%d", &size); err == nil {
			req.PageSize = &size
		}
	}

	resp, err := s.exploreClient.ListLikedYou(ctx, req)

	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to list historical likers from DB: " + err.Error()})
		return
	}

	c.JSON(http.StatusOK, resp)
}

func main() {

	exploreConn, err := grpc.Dial("localhost:50051", grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		panic("Failed to connect to exploreService: " + err.Error())
	}
	defer exploreConn.Close()

	cacheConn, err := grpc.Dial("localhost:50052", grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		panic("Failed to connect to cacheService: " + err.Error())
	}
	defer cacheConn.Close()

	server := &GatewayServer{
		exploreClient: explorePB.NewExploreServiceClient(exploreConn),
		cacheClient:   cachePB.NewCacheServiceClient(cacheConn),
	}

	r := gin.New()
	r.Use(gin.Logger(), gin.Recovery())

	r.POST("/api/v1/decision", server.PutDecisionHandler)            // Cache and Database
	r.GET("/api/v1/liked-you/count", server.GetLikedYouCountHandler) // Cache and Database
	r.GET("/api/v1/liked-you/list", server.ListLikedYouHandler)      // Database
	r.GET("/api/v1/liked-you/new", server.ListNewLikedYouHandler)    // Cache

	r.Run(":8080")
}
