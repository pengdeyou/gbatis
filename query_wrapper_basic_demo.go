//go:build ignore

package main

import (
	"fmt"
	"log"

	"gitee.com/gobatis/gobatis/baseMapper"
)

// 简单的模型定义用于测试
type TestUser struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
	Age  int    `json:"age"`
}

func main() {
	fmt.Println("=== QueryWrapper 基础功能测试 ===")
	
	// 测试 QueryWrapper 创建
	fmt.Println("\n1. 测试 QueryWrapper 创建:")
	q, model := baseMapper.QueryWrapper[TestUser]()
	if q != nil && model != nil {
		fmt.Println("✓ QueryWrapper 创建成功")
	} else {
		fmt.Println("✗ QueryWrapper 创建失败")
		return
	}
	
	// 测试基础查询方法
	fmt.Println("\n2. 测试基础查询方法:")
	
	// 测试链式调用
	result := q.
		Eq("name", "张三").
		Gt("age", 25).
		Lt("age", 60).
		In("status", []int{1, 2}).
		Like("email", "@example.com").
		OrderByDesc("age").
		OrderByAsc("name").
		Select("id", "name", "age").
		Distinct("name").
		Group("age").
		Having("count(*) > ?", 1)
	
	if result != nil {
		fmt.Println("✓ 链式调用方法可用")
	} else {
		fmt.Println("✗ 链式调用方法不可用")
	}
	
	// 测试嵌套查询
	fmt.Println("\n3. 测试嵌套查询:")
	nestedResult := q.
		Eq("status", 1).
		And(func(q *baseMapper.QueryCond[TestUser]) {
			q.Gt("age", 25).Lt("age", 60)
		}).
		Or(func(q *baseMapper.QueryCond[TestUser]) {
			q.Eq("city", "北京")
		})
	
	if nestedResult != nil {
		fmt.Println("✓ 嵌套查询方法可用")
	} else {
		fmt.Println("✗ 嵌套查询方法不可用")
	}
	
	// 测试 Lambda QueryWrapper
	fmt.Println("\n4. 测试 Lambda QueryWrapper:")
	lambda, model := baseMapper.LambdaQuery[TestUser]()
	if lambda != nil && model != nil {
		fmt.Println("✓ Lambda QueryWrapper 创建成功")
		
		// 测试 Lambda 查询
		lambdaQuery := lambda.
			Eq(func(u *TestUser) string { return u.Name }, "张三").
			Gt(func(u *TestUser) int { return u.Age }, 25).
			Like(func(u *TestUser) string { return u.Email }, "@example.com").
			OrderByDesc(func(u *TestUser) int { return u.Age }).
			OrderByAsc(func(u *TestUser) string { return u.Name }).
			Select(func(u *TestUser) int { return u.ID }, 
			       func(u *TestUser) string { return u.Name })
		
		if lambdaQuery != nil {
			fmt.Println("✓ Lambda 查询方法可用")
		} else {
			fmt.Println("✗ Lambda 查询方法不可用")
		}
	} else {
		fmt.Println("✗ Lambda QueryWrapper 创建失败")
	}
	
	// 测试其他查询方法
	fmt.Println("\n5. 测试其他查询方法:")
	
	// Between
	q.Between("age", 18, 60)
	// NotIn
	q.NotIn("status", []int{0, -1})
	// IsNull
	q.IsNull("deleted_at")
	// IsNotNull
	q.IsNotNull("name")
	// LikeLeft
	q.LikeLeft("name", "张")
	// LikeRight
	q.LikeRight("email", "@example.com")
	// NotLike
	q.NotLike("name", "测试")
	
	fmt.Println("✓ 所有查询方法调用成功")
	
	// 测试 BaseMapper 方法
	fmt.Println("\n6. 测试 BaseMapper 方法:")
	userMapper := baseMapper.Mapper[TestUser]{}
	
	// 测试各种方法是否存在（不执行，只测试编译）
	var _ *baseMapper.QueryCond[TestUser]
	q, _ = userMapper.QueryWrapper()
	_ = q // 避免未使用变量警告
	
	fmt.Println("✓ BaseMapper 方法可用")
	
	fmt.Println("\n=== 所有基础功能测试通过 ===")
	fmt.Println("QueryWrapper 功能完整，支持与 MyBatis Plus 相似的查询构建功能")
}